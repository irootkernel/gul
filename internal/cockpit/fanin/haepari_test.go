package fanin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func toolFailure(code string, class contracts.ActionClass) error {
	return &serviceclient.ToolFailure{Failure: contracts.RemoteError{Code: code, Class: class}}
}

func jobSnapshot(cursor int) Observation {
	return Observation{Native: fmt.Appendf(nil, `{"current_cursor":%d,"next_cursor":%d,"more":false,"events":[]}`, cursor, cursor),
		Marker: fmt.Sprint(cursor), Resume: fmt.Sprint(cursor)}
}

func jobPage(job string, cursor int) Observation {
	return Observation{Native: fmt.Appendf(nil, `{"schema":"haepari.observer/v1","type":"page","job_id":%q,"cursor":%d,"events":{"current_cursor":%d,"next_cursor":%d,"more":false,"events":[]}}`,
		job, cursor, cursor, cursor), Marker: fmt.Sprint(cursor), Resume: fmt.Sprint(cursor)}
}

// jobFixture serves per-job Read and Open behavior to a broker that resolves
// one resource stream per Watch job selector.
type jobFixture struct {
	mu    sync.Mutex
	read  map[string]func(int) (Observation, error)
	open  map[string]func(ctx context.Context, call int, resume string, emit func(Observation)) (string, error)
	reads map[string]int
	opens map[string][]string // Resume cursors per open.
	extra []Source
}

func newJobFixture(extra ...Source) *jobFixture {
	return &jobFixture{read: map[string]func(int) (Observation, error){},
		open:  map[string]func(context.Context, int, string, func(Observation)) (string, error){},
		reads: map[string]int{}, opens: map[string][]string{}, extra: extra}
}

func (f *jobFixture) source(job string) Source {
	source := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "/v1/jobs/{id}/events", Resource: job},
		DataKey: HaepariJobEventsDataKey, Mode: "ndjson", ResourceStream: true, Remote: true}
	source.Read = func(context.Context, string) (Observation, error) {
		f.mu.Lock()
		f.reads[job]++
		call, read := f.reads[job], f.read[job]
		f.mu.Unlock()
		if read == nil {
			return jobSnapshot(3), nil
		}
		return read(call)
	}
	source.Open = func(ctx context.Context, resume string, opened func() error, emit func(Observation)) (string, error) {
		f.mu.Lock()
		f.opens[job] = append(f.opens[job], resume)
		call, open := len(f.opens[job]), f.open[job]
		f.mu.Unlock()
		if err := opened(); err != nil {
			return resume, err
		}
		if open == nil {
			<-ctx.Done()
			return resume, ctx.Err()
		}
		return open(ctx, call, resume, emit)
	}
	return source
}

func (f *jobFixture) counts(job string) (reads int, opens []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads[job], slices.Clone(f.opens[job])
}

func (f *jobFixture) broker() *Broker {
	return New(func(_ context.Context, viewer Viewer, tool domain.ToolID) ([]Source, error) {
		var sources []Source
		if viewer.Job != "" && (tool == "" || tool == domain.ToolHaepari) {
			sources = append(sources, f.source(viewer.Job))
		}
		return append(sources, f.extra...), nil
	}, nil)
}

func jobViewer(job string) Viewer {
	return Viewer{Tool: domain.ToolHaepari, Origin: Local, PrincipalRef: "owner", Job: job}
}

// frames drains the delivered frames without blocking.
func frames(t *testing.T, s *Subscription) []Frame {
	t.Helper()
	var out []Frame
	ready := func() bool {
		s.broker.mu.Lock()
		defer s.broker.mu.Unlock()
		return len(s.queue) != 0 || len(s.fresh) != 0 || s.haepariLost != 0
	}
	for ready() {
		frame, err := s.Next()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, frame)
	}
	return out
}

func states(frames []Frame) []string {
	var out []string
	for _, frame := range frames {
		switch {
		case frame.State != "":
			out = append(out, frame.Type+":"+frame.State)
		case frame.Data != nil:
			out = append(out, frame.Type+":data")
		default:
			out = append(out, frame.Type)
		}
	}
	return out
}

func endOn(done <-chan struct{}) func(context.Context, int, string, func(Observation)) (string, error) {
	return func(ctx context.Context, _ int, resume string, _ func(Observation)) (string, error) {
		select {
		case <-ctx.Done():
			return resume, ctx.Err()
		case <-done:
			return resume, nil // The end record.
		}
	}
}

func TestHaepariJobStreamsFIFOAndBusyReplay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobFixture()
		ends := map[string]chan struct{}{}
		for i := 1; i <= 6; i++ {
			job := fmt.Sprintf("j%d", i)
			ends[job] = make(chan struct{})
			f.open[job] = endOn(ends[job])
		}
		b := f.broker()
		defer b.Close()
		subs := map[string]*Subscription{}
		for i := 1; i <= 6; i++ {
			job := fmt.Sprintf("j%d", i)
			subs[job] = subscribe(t, b, jobViewer(job), Visible, "")
		}
		synctest.Wait()
		for i := 1; i <= 6; i++ {
			job := fmt.Sprintf("j%d", i)
			_, opens := f.counts(job)
			want := []string{"snapshot:data"}
			if i > resourceStreamLimit {
				want, opens = []string{"snapshot:busy"}, append(opens, "queued")
			}
			if got := states(frames(t, subs[job])); !slices.Equal(got, want) || len(opens) != 1 {
				t.Fatalf("%s frames %v opens %v", job, got, opens)
			}
		}
		// A late viewer of a queued job receives the replayed busy state.
		late := subscribe(t, b, jobViewer("j5"), Visible, "")
		synctest.Wait()
		if got := states(frames(t, late)); !slices.Equal(got, []string{"snapshot:busy"}) {
			t.Fatalf("late queued viewer %v", got)
		}
		// Ending j2 frees one slot. The first queued job starts, not j6.
		close(ends["j2"])
		synctest.Wait()
		if reads, _ := f.counts("j5"); reads != 1 {
			t.Fatalf("j5 did not start after j2 ended")
		}
		if reads, _ := f.counts("j6"); reads != 0 {
			t.Fatalf("j6 overtook j5")
		}
		if got := states(frames(t, late)); !slices.Equal(got, []string{"snapshot:data"}) {
			t.Fatalf("busy not replaced by the first snapshot: %v", got)
		}
		close(ends["j3"])
		synctest.Wait()
		if reads, _ := f.counts("j6"); reads != 1 {
			t.Fatalf("j6 did not start after j3 ended")
		}
		if reads, _ := f.counts("j2"); reads != 1 {
			t.Fatalf("an ended stream restarted while demand remained")
		}
	})
}

func TestHaepariJobStreamTerminalStatesFreeSlots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobFixture()
		release := make(chan struct{})
		for i := 1; i <= 4; i++ {
			f.read[fmt.Sprintf("j%d", i)] = func(int) (Observation, error) {
				<-release
				return Observation{}, toolFailure("NOT_FOUND", contracts.ActionTargetMissing)
			}
		}
		b := f.broker()
		defer b.Close()
		var subs []*Subscription
		for i := 1; i <= 5; i++ {
			subs = append(subs, subscribe(t, b, jobViewer(fmt.Sprintf("j%d", i)), Visible, ""))
		}
		synctest.Wait()
		close(release)
		time.Sleep(time.Minute)
		synctest.Wait()
		for i, sub := range subs[:4] {
			frames := frames(t, sub)
			if got := states(frames); !slices.Equal(got, []string{"snapshot:target_missing"}) ||
				frames[0].Error == nil || frames[0].Error.Code != "NOT_FOUND" || frames[0].Data != nil {
				t.Fatalf("j%d frames %+v", i+1, frames)
			}
			if reads, opens := f.counts(fmt.Sprintf("j%d", i+1)); reads != 1 || len(opens) != 0 {
				t.Fatalf("stopped node retried: reads %d opens %v", reads, opens)
			}
		}
		if got := states(frames(t, subs[4])); !slices.Equal(got, []string{"snapshot:busy", "snapshot:data"}) {
			t.Fatalf("queued job did not start after terminal stops: %v", got)
		}
		late := subscribe(t, b, jobViewer("j1"), Visible, "")
		synctest.Wait()
		if got := states(frames(t, late)); !slices.Equal(got, []string{"snapshot:target_missing"}) {
			t.Fatalf("late viewer of a stopped job: %v", got)
		}
		if reads, _ := f.counts("j1"); reads != 1 {
			t.Fatal("late viewer restarted a stopped job stream")
		}
	})
}

func TestHaepariJobStreamPersistentUnavailableIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobFixture()
		f.read["j1"] = func(int) (Observation, error) {
			return Observation{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
		}
		b := f.broker()
		defer b.Close()
		sub := subscribe(t, b, jobViewer("j1"), Visible, "")
		time.Sleep(30 * time.Second)
		synctest.Wait()
		before, _ := f.counts("j1")
		time.Sleep(60 * time.Second)
		synctest.Wait()
		after, _ := f.counts("j1")
		if after-before > 60/5+1 || after-before < 60/5-1 {
			t.Fatalf("%d snapshot reads in 60 s after backoff", after-before)
		}
		got := frames(t, sub)
		if !slices.Equal(states(got), []string{"snapshot:unavailable"}) || got[0].Error.Code != "STORAGE_UNAVAILABLE" ||
			got[0].Error.Class != contracts.ActionUnavailable || got[0].Error.Retryable {
			t.Fatalf("persistent outage frames %+v", got)
		}
	})
}

func TestHaepariPurgedJobIsPerSourceReplacement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type marker = serviceclient.ChangeMarker
		var baselines atomic.Int32
		changes := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "changes.wait"}, DataKey: HaepariChangesDataKey,
			Mode: "wait", InvalidationOnly: true, Remote: true}
		changes.Baseline = func(context.Context) (marker, error) {
			baselines.Add(1)
			return marker{Epoch: "e", Generation: 1}, nil
		}
		changes.Read = func(context.Context, string) (Observation, error) { return Observation{Native: []byte("{}")}, nil }
		changes.Wait = func(ctx context.Context, _ marker) (marker, error) {
			<-ctx.Done()
			return marker{}, ctx.Err()
		}
		f := newJobFixture(changes)
		purge := make(chan struct{})
		f.open["j1"] = func(ctx context.Context, _ int, resume string, emit func(Observation)) (string, error) {
			emit(jobPage("j1", 4))
			<-purge
			replacement := jobPage("j1", 9)
			replacement.Native = []byte(`{"schema":"haepari.observer/v1","type":"resync","job_id":"j1","cursor":9,"events":{"current_cursor":9,"next_cursor":9,"more":false,"events":[]}}`)
			replacement.Replace = true
			emit(replacement)
			<-ctx.Done()
			return "9", ctx.Err()
		}
		b := f.broker()
		defer b.Close()
		viewer := jobViewer("j1")
		viewer.Tool = ""
		sub := subscribe(t, b, viewer, Visible, "")
		synctest.Wait()
		frames(t, sub)
		epoch := b.tool(domain.ToolHaepari).resyncEpoch
		close(purge)
		synctest.Wait()
		got := frames(t, sub)
		if !slices.Equal(states(got), []string{"snapshot:data"}) || got[0].Source != HaepariJobEventsDataKey || got[0].Data["type"] != "resync" {
			t.Fatalf("purge frames %+v", got)
		}
		if b.tool(domain.ToolHaepari).resyncEpoch != epoch || baselines.Load() != 1 {
			t.Fatalf("purge caused a tool resync or a wait restart: baselines %d", baselines.Load())
		}
	})
}

func TestHaepariJobStreamReconnectFailures(t *testing.T) {
	for _, tc := range []struct {
		code  string
		class contracts.ActionClass
		state string
	}{
		{"NOT_FOUND", contracts.ActionTargetMissing, "target_missing"},
		{"RESULT_UNAVAILABLE", contracts.ActionEmpty, "empty"},
		{"INVALID_REQUEST", contracts.ActionFixRequest, "incompatible"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newJobFixture()
				f.read["j1"] = func(call int) (Observation, error) { return jobSnapshot(3 + 4*(call-1)), nil }
				f.open["j1"] = func(ctx context.Context, call int, resume string, emit func(Observation)) (string, error) {
					if call == 1 {
						emit(jobPage("j1", 4))
						return "4", io.ErrUnexpectedEOF // DropStream after the first page.
					}
					return resume, toolFailure(tc.code, tc.class) // FailOpen, persistent.
				}
				b := f.broker()
				defer b.Close()
				sub := subscribe(t, b, jobViewer("j1"), Visible, "")
				for i := 2; i <= 5; i++ {
					subscribe(t, b, jobViewer(fmt.Sprintf("j%d", i)), Visible, "")
				}
				time.Sleep(time.Minute)
				synctest.Wait()
				got := states(frames(t, sub))
				want := []string{"snapshot:data", "event:data", "snapshot:unavailable", "snapshot:" + tc.state}
				if tc.class == contracts.ActionFixRequest {
					want = slices.Insert(want, 3, "snapshot:data") // The replacement snapshot.
				}
				if !slices.Equal(got, want) {
					t.Fatalf("frames %v, want %v", got, want)
				}
				reads, opens := f.counts("j1")
				wantOpens := []string{"3", "4"}
				if tc.class == contracts.ActionFixRequest {
					// The stale cursor is dropped once, and the stream resumes from
					// the new snapshot cursor. The second rejection stops the node.
					wantOpens = []string{"3", "4", "7"}
				}
				if !slices.Equal(opens, wantOpens) || reads != len(wantOpens)-1 {
					t.Fatalf("reads %d opens %v, want %v", reads, opens, wantOpens)
				}
				if reads, _ := f.counts("j5"); reads != 1 {
					t.Fatal("stopped node did not free its slot for the queued job")
				}
			})
		})
	}
}

func TestHaepariLateViewerAfterOutageGetsDataSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobFixture()
		f.open["j1"] = func(ctx context.Context, call int, resume string, emit func(Observation)) (string, error) {
			switch call {
			case 1:
				emit(jobPage("j1", 4))
				return "4", io.ErrUnexpectedEOF
			case 2:
				return resume, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			emit(jobPage("j1", 5))
			<-ctx.Done()
			return "5", ctx.Err()
		}
		b := f.broker()
		defer b.Close()
		first := subscribe(t, b, jobViewer("j1"), Visible, "")
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := states(frames(t, first)); !slices.Equal(got, []string{"snapshot:data", "event:data", "snapshot:unavailable", "event:data"}) {
			t.Fatalf("outage frames %v", got)
		}
		late := subscribe(t, b, jobViewer("j1"), Visible, "")
		synctest.Wait()
		got := frames(t, late)
		if !slices.Equal(states(got), []string{"snapshot:data"}) || got[0].Data["current_cursor"] == nil {
			t.Fatalf("late viewer after recovery %+v", got)
		}
	})
}

func TestHaepariInvalidationWaitRetriesInPlace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type marker = serviceclient.ChangeMarker
		var down atomic.Bool
		var baselines, waits, active, maxActive atomic.Int32
		down.Store(true)
		source := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "changes.wait"}, DataKey: HaepariChangesDataKey,
			Mode: "wait", InvalidationOnly: true, Remote: true}
		source.Baseline = func(context.Context) (marker, error) {
			baselines.Add(1)
			if down.Load() {
				return marker{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			return marker{Epoch: "e", Generation: 1}, nil
		}
		source.Read = func(context.Context, string) (Observation, error) { return Observation{Native: []byte("{}")}, nil }
		source.Wait = func(ctx context.Context, _ marker) (marker, error) {
			waits.Add(1)
			n := active.Add(1)
			defer active.Add(-1)
			for current := maxActive.Load(); n > current && !maxActive.CompareAndSwap(current, n); current = maxActive.Load() {
			}
			select {
			case <-ctx.Done():
				return marker{}, ctx.Err()
			case <-time.After(25 * time.Second): // The long-poll timeout: no change.
				return marker{Epoch: "e", Generation: 1}, nil
			}
		}
		b := fixtureBroker(source)
		defer b.Close()
		var subs []*Subscription
		for _, origin := range []Origin{Local, Desktop, Remote} {
			subs = append(subs, subscribe(t, b, Viewer{Origin: origin, PrincipalRef: "owner"}, Visible, ""))
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := baselines.Load(); got > 1+60/5+2 || got < 60/5 {
			t.Fatalf("%d baseline attempts in one minute", got)
		}
		for _, sub := range subs {
			got := frames(t, sub)
			if !slices.Equal(states(got), []string{"snapshot:unavailable"}) || got[0].Source != HaepariChangesDataKey ||
				got[0].Error == nil || got[0].Error.Code != "STORAGE_UNAVAILABLE" {
				t.Fatalf("outage frames %+v", got)
			}
		}
		down.Store(false)
		time.Sleep(6 * time.Second)
		synctest.Wait()
		// A successful baseline and read do not end the outage; the wait does.
		for _, sub := range subs {
			if got := frames(t, sub); len(got) != 0 {
				t.Fatalf("outage ended before a successful wait: %v", states(got))
			}
		}
		time.Sleep(25 * time.Second)
		synctest.Wait()
		for _, sub := range subs {
			if got := states(frames(t, sub)); !slices.Equal(got, []string{"snapshot:current"}) {
				t.Fatalf("recovery frames %v", got)
			}
		}
		if counts := b.runningWaitWorkers(); counts[source.Key] != 1 || len(counts) != 1 {
			t.Fatalf("running wait workers %v", counts)
		}
		if waits.Load() != 2 || maxActive.Load() != 1 {
			t.Fatalf("waits %d concurrent %d", waits.Load(), maxActive.Load())
		}
	})
}

// A wait that fails while the baseline and the read succeed is one outage:
// it reports unavailable once and ends with one current frame on the next
// successful wait.
func TestHaepariWaitOnlyFaultDoesNotFlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type marker = serviceclient.ChangeMarker
		var failing atomic.Bool
		var reads atomic.Int32
		failing.Store(true)
		source := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "changes.wait"}, DataKey: HaepariChangesDataKey,
			Mode: "wait", InvalidationOnly: true, Remote: true}
		source.Baseline = func(context.Context) (marker, error) { return marker{Epoch: "e", Generation: 1}, nil }
		source.Read = func(context.Context, string) (Observation, error) {
			reads.Add(1)
			return Observation{Native: []byte("{}")}, nil
		}
		source.Wait = func(ctx context.Context, _ marker) (marker, error) {
			if failing.Load() {
				return marker{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			select {
			case <-ctx.Done():
				return marker{}, ctx.Err()
			case <-time.After(25 * time.Second):
				return marker{Epoch: "e", Generation: 1}, nil
			}
		}
		b := fixtureBroker(source)
		defer b.Close()
		sub := subscribe(t, b, localViewer, Visible, "")
		time.Sleep(time.Minute)
		synctest.Wait()
		got := frames(t, sub)
		if !slices.Equal(states(got), []string{"snapshot:current", "snapshot:unavailable"}) ||
			got[1].Error == nil || got[1].Error.Code == BindingLost {
			t.Fatalf("wait-only outage frames %+v", got)
		}
		if reads.Load() != 1 {
			t.Fatalf("%d snapshot reads during a reported outage", reads.Load())
		}
		failing.Store(false)
		time.Sleep(31 * time.Second)
		synctest.Wait()
		if got := states(frames(t, sub)); !slices.Equal(got, []string{"snapshot:current"}) {
			t.Fatalf("recovery frames %v", got)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := frames(t, sub); len(got) != 0 {
			t.Fatalf("unchanged waits republished: %v", states(got))
		}
	})
}

// An unclassified contract failure of one job stream stays with that job: no
// tool resync, no restart of the invalidation wait or of other job streams.
func TestHaepariUnclassifiedJobFailureStaysLocal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type marker = serviceclient.ChangeMarker
		var baselines atomic.Int32
		changes := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "changes.wait"}, DataKey: HaepariChangesDataKey,
			Mode: "wait", InvalidationOnly: true, Remote: true}
		changes.Baseline = func(context.Context) (marker, error) {
			baselines.Add(1)
			return marker{Epoch: "e", Generation: 1}, nil
		}
		changes.Read = func(context.Context, string) (Observation, error) { return Observation{Native: []byte("{}")}, nil }
		changes.Wait = func(ctx context.Context, _ marker) (marker, error) {
			<-ctx.Done()
			return marker{}, ctx.Err()
		}
		f := newJobFixture(changes)
		// j1: a snapshot without next_cursor. j2: a record without a cursor.
		f.read["j1"] = func(int) (Observation, error) {
			value := jobSnapshot(3)
			value.Resume = ""
			return value, nil
		}
		f.open["j2"] = func(_ context.Context, _ int, resume string, emit func(Observation)) (string, error) {
			emit(jobPage("j2", 4))
			return "", contracts.ErrIncompatible
		}
		b := f.broker()
		defer b.Close()
		healthy := subscribe(t, b, jobViewer("j3"), Visible, "")
		synctest.Wait()
		frames(t, healthy)
		epoch := b.tool(domain.ToolHaepari).resyncEpoch
		first := subscribe(t, b, jobViewer("j1"), Visible, "")
		second := subscribe(t, b, jobViewer("j2"), Visible, "")
		time.Sleep(time.Minute)
		synctest.Wait()
		for job, want := range map[*Subscription][]string{
			first:  {"snapshot:incompatible"},
			second: {"snapshot:data", "event:data", "snapshot:incompatible"},
		} {
			got := slices.DeleteFunc(frames(t, job), func(frame Frame) bool { return frame.Source != HaepariJobEventsDataKey })
			if !slices.Equal(states(got), want) || got[len(got)-1].Error.Class != contracts.ActionIncompatible {
				t.Fatalf("frames %v, want %v", states(got), want)
			}
		}
		if got := frames(t, healthy); len(got) != 0 {
			t.Fatalf("another job's viewer saw %v", states(got))
		}
		if b.tool(domain.ToolHaepari).resyncEpoch != epoch || baselines.Load() != 1 {
			t.Fatalf("job failure caused a tool resync or a wait restart: baselines %d", baselines.Load())
		}
		for job, want := range map[string]int{"j1": 1, "j2": 1, "j3": 1} {
			if reads, opens := f.counts(job); reads != want || len(opens) > 1 {
				t.Fatalf("%s restarted: reads %d opens %v", job, reads, opens)
			}
		}
	})
}

// A queued job that starts no longer replays busy, even when its first read
// fails with an uncached unavailable state.
func TestHaepariStartedStreamClearsBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobFixture()
		ends := map[string]chan struct{}{}
		for i := 1; i <= 4; i++ {
			job := fmt.Sprintf("j%d", i)
			ends[job] = make(chan struct{})
			f.open[job] = endOn(ends[job])
		}
		f.read["j5"] = func(call int) (Observation, error) {
			if call == 1 {
				return Observation{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			return jobSnapshot(3), nil
		}
		b := f.broker()
		defer b.Close()
		for i := 1; i <= 5; i++ {
			subscribe(t, b, jobViewer(fmt.Sprintf("j%d", i)), Visible, "")
		}
		synctest.Wait()
		close(ends["j1"])
		synctest.Wait() // j5 started; its first read failed and it is backing off.
		late := subscribe(t, b, jobViewer("j5"), Visible, "")
		synctest.Wait()
		if got := frames(t, late); len(got) != 0 {
			t.Fatalf("late viewer of a started stream: %v", states(got))
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if got := states(frames(t, late)); !slices.Equal(got, []string{"snapshot:data"}) {
			t.Fatalf("late viewer after the first snapshot: %v", got)
		}
	})
}

// A rebuild (here from a stale Subscribe cursor) replays a stopped or queued
// job's cached state instead of reading it again.
func TestHaepariRebuildReplaysCachedJobState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobFixture()
		f.read["j1"] = func(int) (Observation, error) {
			return Observation{}, toolFailure("NOT_FOUND", contracts.ActionTargetMissing)
		}
		for i := 2; i <= 5; i++ {
			f.open[fmt.Sprintf("j%d", i)] = endOn(make(chan struct{}))
		}
		b := f.broker()
		defer b.Close()
		for i := 1; i <= 6; i++ {
			subscribe(t, b, jobViewer(fmt.Sprintf("j%d", i)), Visible, "")
		}
		synctest.Wait()
		for job, want := range map[string]string{"j1": "target_missing", "j6": "busy"} {
			sub := subscribe(t, b, jobViewer(job), Visible, "stale.1")
			got := make(chan []Frame, 1)
			go func() {
				var out []Frame
				for range 2 {
					frame, err := sub.Next()
					if err != nil {
						break
					}
					out = append(out, frame)
				}
				got <- out
			}()
			select {
			case frames := <-got:
				if !slices.Equal(states(frames), []string{"resync", "snapshot:" + want}) {
					t.Fatalf("%s rebuild frames %v", job, states(frames))
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("%s rebuild delivered no cached state", job)
			}
		}
		if reads, _ := f.counts("j1"); reads != 1 {
			t.Fatalf("rebuild read the stopped job again: %d reads", reads)
		}
		if reads, _ := f.counts("j6"); reads != 0 {
			t.Fatalf("rebuild read the queued job: %d reads", reads)
		}
	})
}

func TestHaepariClassifiedWaitFailureQuarantines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type marker = serviceclient.ChangeMarker
		var waits atomic.Int32
		source := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "changes.wait"}, DataKey: HaepariChangesDataKey,
			Mode: "wait", InvalidationOnly: true, Remote: true}
		source.Baseline = func(context.Context) (marker, error) { return marker{Epoch: "e", Generation: 1}, nil }
		source.Read = func(context.Context, string) (Observation, error) { return Observation{Native: []byte("{}")}, nil }
		source.Wait = func(context.Context, marker) (marker, error) {
			waits.Add(1)
			return marker{}, toolFailure("INVALID_REQUEST", contracts.ActionFixRequest)
		}
		b := fixtureBroker(source)
		defer b.Close()
		sub := subscribe(t, b, localViewer, Visible, "")
		time.Sleep(time.Minute)
		synctest.Wait()
		// The quarantine drops the queued invalidation and resyncs once.
		if got := states(frames(t, sub)); !slices.Equal(got, []string{"resync", "incompatible"}) {
			t.Fatalf("frames %v", got)
		}
		if waits.Load() != 1 {
			t.Fatalf("quarantined wait retried: %d", waits.Load())
		}
	})
}

// A tool-declared binding_lost code never reaches an outage or job-stream
// frame: only the live-loss frame carries it.
func TestHaepariSanitizedFailureNeverBindingLost(t *testing.T) {
	for _, class := range []contracts.ActionClass{contracts.ActionUnavailable, contracts.ActionIncompatible, contracts.ActionEmpty} {
		got := sanitizedFailure(toolFailure(BindingLost, class), contracts.ActionUnavailable)
		if got.Code != string(contracts.ActionUnavailable) || got.Class != class {
			t.Fatalf("%s: sanitized %+v", class, got)
		}
	}
	if got := sanitizedFailure(toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable), contracts.ActionUnavailable); got.Code != "STORAGE_UNAVAILABLE" {
		t.Fatalf("declared code changed: %+v", got)
	}
	if got := sanitizedFailure(errors.New("transport"), contracts.ActionIncompatible); got.Code != "incompatible" || got.Class != contracts.ActionIncompatible {
		t.Fatalf("fallback: %+v", got)
	}

	t.Run("WaitOutage", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			type marker = serviceclient.ChangeMarker
			source := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "changes.wait"}, DataKey: HaepariChangesDataKey,
				Mode: "wait", InvalidationOnly: true, Remote: true}
			source.Baseline = func(context.Context) (marker, error) { return marker{Epoch: "e", Generation: 1}, nil }
			source.Read = func(context.Context, string) (Observation, error) { return Observation{Native: []byte("{}")}, nil }
			source.Wait = func(context.Context, marker) (marker, error) {
				return marker{}, toolFailure(BindingLost, contracts.ActionUnavailable)
			}
			b := fixtureBroker(source)
			defer b.Close()
			sub := subscribe(t, b, localViewer, Visible, "")
			time.Sleep(time.Minute)
			synctest.Wait()
			got := frames(t, sub)
			if !slices.Equal(states(got), []string{"snapshot:current", "snapshot:unavailable"}) ||
				got[1].Error == nil || got[1].Error.Code != "unavailable" || got[1].Error.Class != contracts.ActionUnavailable {
				t.Fatalf("outage frames %+v", got)
			}
		})
	})

	t.Run("JobStream", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			type marker = serviceclient.ChangeMarker
			changes := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "changes.wait"}, DataKey: HaepariChangesDataKey,
				Mode: "wait", InvalidationOnly: true, Remote: true}
			changes.Baseline = func(context.Context) (marker, error) { return marker{Epoch: "e", Generation: 1}, nil }
			changes.Read = func(context.Context, string) (Observation, error) { return Observation{Native: []byte("{}")}, nil }
			changes.Wait = func(ctx context.Context, _ marker) (marker, error) {
				<-ctx.Done()
				return marker{}, ctx.Err()
			}
			f := newJobFixture(changes)
			f.read["j1"] = func(int) (Observation, error) { return Observation{}, toolFailure(BindingLost, contracts.ActionEmpty) }
			b := f.broker()
			defer b.Close()
			sub := subscribe(t, b, jobViewer("j1"), Visible, "")
			time.Sleep(time.Second)
			synctest.Wait()
			var job []Frame
			for _, frame := range frames(t, sub) {
				if frame.Source == HaepariJobEventsDataKey {
					job = append(job, frame)
				}
			}
			if len(job) != 1 || job[0].State != "empty" || job[0].Error == nil || job[0].Error.Code != "empty" {
				t.Fatalf("job-stream frames %+v", job)
			}
		})
	})
}

func TestHaepariLiveLossFrame(t *testing.T) {
	for _, tc := range []struct {
		err   error
		state string
	}{
		{serviceclient.ErrUnavailable, "unavailable"},
		{contracts.ErrIncompatible, "incompatible"},
	} {
		t.Run(tc.state, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var failing atomic.Bool
				source := fixtureSource(domain.ToolHaepari, "changes.wait", "wait")
				source.DataKey, source.InvalidationOnly = HaepariChangesDataKey, true
				source.Baseline = func(context.Context) (serviceclient.ChangeMarker, error) {
					return serviceclient.ChangeMarker{Epoch: "e"}, nil
				}
				source.Wait = func(ctx context.Context, _ serviceclient.ChangeMarker) (serviceclient.ChangeMarker, error) {
					<-ctx.Done()
					return serviceclient.ChangeMarker{}, ctx.Err()
				}
				b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
					if failing.Load() {
						return nil, tc.err
					}
					return []Source{source}, nil
				}, nil)
				defer b.Close()
				sub := subscribe(t, b, localViewer, Visible, "")
				synctest.Wait()
				frames(t, sub)
				failing.Store(true)
				b.Refresh(domain.ToolHaepari)
				synctest.Wait()
				got := frames(t, sub)
				if len(got) != 1 || got[0].Source != HaepariChangesDataKey || got[0].State != tc.state ||
					got[0].Error == nil || got[0].Error.Class != contracts.ActionClass(tc.state) ||
					got[0].Error.Code != BindingLost || got[0].Cursor != "" {
					t.Fatalf("live loss frames %+v", got)
				}
				// A second failing refresh before delivery reports nothing new.
				b.Refresh(domain.ToolHaepari)
				synctest.Wait()
				if got := frames(t, sub); len(got) != 0 {
					t.Fatalf("repeated loss frames %+v", got)
				}
				failing.Store(false)
				b.Refresh(domain.ToolHaepari)
				synctest.Wait()
				if got := states(frames(t, sub)); !slices.Equal(got, []string{"resync", "snapshot:current"}) {
					t.Fatalf("recovery frames %v", got)
				}
				if errors.Is(tc.err, contracts.ErrIncompatible) && len(b.tool(domain.ToolHaepari).incompatible) != 0 {
					t.Fatal("live loss quarantined the recovered source")
				}
			})
		})
	}
}

// E26-FB-001 / G-17: the first post-fault wait uses WaitRecovery (1 s) so an
// idle controller recovers promptly instead of waiting 25 s, while a failing
// recovery wait keeps waitRetry escalated and never flaps.
func TestHaepariPostFaultRecoveryUsesShortWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type marker = serviceclient.ChangeMarker
		const epoch = "00000000000000000000000000000001"
		var waitDown atomic.Bool
		var normalWaits, recoveryWaits atomic.Int32
		waitDown.Store(true)
		source := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "changes.wait"}, DataKey: HaepariChangesDataKey,
			Mode: "wait", InvalidationOnly: true, Remote: true}
		source.Baseline = func(context.Context) (marker, error) { return marker{Epoch: epoch, Generation: 1}, nil }
		source.Read = func(context.Context, string) (Observation, error) { return Observation{Native: []byte("{}")}, nil }
		source.Wait = func(ctx context.Context, _ marker) (marker, error) {
			normalWaits.Add(1)
			if waitDown.Load() {
				return marker{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			select {
			case <-ctx.Done():
				return marker{}, ctx.Err()
			case <-time.After(25 * time.Second):
				return marker{Epoch: epoch, Generation: 1}, nil
			}
		}
		source.WaitRecovery = func(ctx context.Context, _ marker) (marker, error) {
			recoveryWaits.Add(1)
			if waitDown.Load() {
				return marker{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			select {
			case <-ctx.Done():
				return marker{}, ctx.Err()
			case <-time.After(time.Second):
				return marker{Epoch: epoch, Generation: 1}, nil
			}
		}
		b := fixtureBroker(source)
		defer b.Close()
		sub := subscribe(t, b, localViewer, Visible, "")
		// Initial snapshot succeeds, first normal wait fails -> unavailable,
		// then WaitRecovery fails under escalated 1s -> 2s -> 5s backoff.
		time.Sleep(15 * time.Second)
		synctest.Wait()
		got := frames(t, sub)
		if !slices.Equal(states(got), []string{"snapshot:current", "snapshot:unavailable"}) {
			t.Fatalf("outage frames %v", states(got))
		}
		// Backoff stayed escalated (1 + 2 + 5 + 5 = 13 s -> ~4 recovery attempts, not 15).
		if r := recoveryWaits.Load(); r < 2 || r > 5 {
			t.Fatalf("recovery waits during 15 s outage = %d", r)
		}
		if normalWaits.Load() != 1 {
			t.Fatalf("normal waits during outage = %d, want 1", normalWaits.Load())
		}
		// Controller becomes healthy while idle: recovers within one retry (<=5 s) + 1 s wait,
		// well below the 25 s normal wait timeout.
		waitDown.Store(false)
		time.Sleep(7 * time.Second)
		synctest.Wait()
		if got := states(frames(t, sub)); !slices.Equal(got, []string{"snapshot:current"}) {
			t.Fatalf("short-wait recovery frames %v", got)
		}
		recoveredCount := recoveryWaits.Load()
		// After recovery, subsequent idle waits return to normal 25 s Wait, not WaitRecovery.
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if recoveryWaits.Load() != recoveredCount {
			t.Fatalf("WaitRecovery called after recovery: %d -> %d", recoveredCount, recoveryWaits.Load())
		}
		if normalWaits.Load() < 2 {
			t.Fatalf("did not return to normal Wait after recovery: %d", normalWaits.Load())
		}
	})
}

// If Wait fails at epoch A and the controller recovers at epoch B (A -> fault ->
// B -> B), the worker preserves the last healthy epoch A across the outage and
// emits a tool-wide resync rather than a plain current frame.
func TestHaepariOutageEpochChangeEmitsResync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type marker = serviceclient.ChangeMarker
		const (
			epochA = "0000000000000000000000000000000a"
			epochB = "0000000000000000000000000000000b"
		)
		var mu sync.Mutex
		epoch := epochA
		faulting := false
		currentEpoch := func() string {
			mu.Lock()
			defer mu.Unlock()
			return epoch
		}
		isFaulting := func() bool {
			mu.Lock()
			defer mu.Unlock()
			return faulting
		}
		source := Source{Key: Key{Tool: domain.ToolHaepari, Stream: "changes.wait"}, DataKey: HaepariChangesDataKey,
			Mode: "wait", InvalidationOnly: true, Remote: true}
		source.Baseline = func(context.Context) (marker, error) {
			if isFaulting() {
				return marker{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			return marker{Epoch: currentEpoch(), Generation: 1}, nil
		}
		source.Read = func(context.Context, string) (Observation, error) { return Observation{Native: []byte("{}")}, nil }
		faultHit := make(chan struct{}, 1)
		source.Wait = func(ctx context.Context, after marker) (marker, error) {
			if isFaulting() {
				select {
				case faultHit <- struct{}{}:
				default:
				}
				return marker{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			// Fail once on the first wait at epoch A to enter the outage.
			if after.Epoch == epochA {
				mu.Lock()
				faulting = true
				mu.Unlock()
				select {
				case faultHit <- struct{}{}:
				default:
				}
				return marker{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			select {
			case <-ctx.Done():
				return marker{}, ctx.Err()
			case <-time.After(25 * time.Second):
				return marker{Epoch: currentEpoch(), Generation: 1}, nil
			}
		}
		source.WaitRecovery = func(ctx context.Context, _ marker) (marker, error) {
			if isFaulting() {
				return marker{}, toolFailure("STORAGE_UNAVAILABLE", contracts.ActionUnavailable)
			}
			select {
			case <-ctx.Done():
				return marker{}, ctx.Err()
			case <-time.After(time.Second):
				return marker{Epoch: currentEpoch(), Generation: 1}, nil
			}
		}
		b := fixtureBroker(source)
		defer b.Close()
		sub := subscribe(t, b, localViewer, Visible, "")
		<-faultHit
		synctest.Wait()
		if got := states(frames(t, sub)); !slices.Equal(got, []string{"snapshot:current", "snapshot:unavailable"}) {
			t.Fatalf("initial + outage frames %v", got)
		}
		// Controller restarts onto epoch B while still idle (B -> B).
		mu.Lock()
		epoch = epochB
		faulting = false
		mu.Unlock()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if got := states(frames(t, sub)); !slices.Equal(got, []string{"resync", "snapshot:current"}) {
			t.Fatalf("recovery across epoch change frames %v, want [resync snapshot:current]", got)
		}
	})
}
