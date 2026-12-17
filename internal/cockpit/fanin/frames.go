package fanin

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// BindingLost is the error code of a live-loss frame: the subscription holds
// no source for the tool and must subscribe again. Tool-declared failure codes
// never carry it (sanitizedFailure, mulgaeStateValue), so it tells a live
// loss apart from an in-place outage on the same source.
const BindingLost = "binding_lost"

// SorageChangesDataKey is the Watch source key for Sorage's per-domain change
// marker poll (runtime.changes).
const SorageChangesDataKey = "sorage.changes"

// Frame contains only browser-safe data. Cursor is a broker position, never
// an upstream cursor, handle or epoch.
type Frame struct {
	Type                 string                 `json:"type"`
	Tool                 domain.ToolID          `json:"tool,omitempty"`
	Source               string                 `json:"source,omitempty"`
	Cursor               string                 `json:"cursor,omitempty"`
	Subscription         string                 `json:"subscription,omitempty"`
	Data                 map[string]any         `json:"data,omitempty"`
	WorktreeRef          anchors.Ref            `json:"worktree_ref,omitempty"`
	State                string                 `json:"state,omitempty"`
	ObservedAt           *time.Time             `json:"observed_at,omitempty"`
	Observe              json.RawMessage        `json:"observe,omitempty"`
	DAG                  json.RawMessage        `json:"dag,omitempty"`
	Error                *contracts.RemoteError `json:"error,omitempty"`
	LibraryPolicyChanged bool                   `json:"-"`
}

// Next is called by one writer. A blocked writer cannot block the broker or
// cause another subscriber to recover.
func (s *Subscription) Next() (Frame, error) {
	b := s.broker
	for {
		b.mu.Lock()
		if err := s.ctx.Err(); err != nil {
			b.mu.Unlock()
			return Frame{}, err
		}
		if epoch := s.podwayResync; epoch != 0 && s.focus != Hidden {
			s.podwayResync = 0
			if epoch == b.tool(domain.ToolPodway).resyncEpoch {
				s.seenResyncEpoch[domain.ToolPodway] = epoch
				b.mu.Unlock()
				return Frame{Type: "resync", Tool: domain.ToolPodway, Source: "podway.status"}, nil
			}
		}
		if s.sanhoIncompatible != 0 && s.focus != Hidden {
			s.sanhoIncompatible = 0
			s.sanhoResync = 0
			s.sanhoNoticePending = false
			s.seenResyncEpoch[domain.ToolSanho] = b.tool(domain.ToolSanho).resyncEpoch
			b.mu.Unlock()
			return Frame{Type: "incompatible", Tool: domain.ToolSanho, Source: "sanho.status"}, nil
		}
		if s.sanhoResync != 0 && s.focus != Hidden {
			s.sanhoResync = 0
			s.sanhoIncompatible = 0
			s.sanhoNoticePending = false
			s.seenResyncEpoch[domain.ToolSanho] = b.tool(domain.ToolSanho).resyncEpoch
			b.mu.Unlock()
			return Frame{Type: "resync", Tool: domain.ToolSanho, Source: "sanho.status"}, nil
		}
		if s.mulgaeLost != 0 && s.focus != Hidden {
			class := s.mulgaeLostState
			s.mulgaeLost, s.mulgaePending = 0, false
			s.seenResyncEpoch[domain.ToolMulgae] = b.tool(domain.ToolMulgae).resyncEpoch
			b.mu.Unlock()
			return Frame{Type: "snapshot", Tool: domain.ToolMulgae, Source: "mulgae.runs",
				State: string(class), Error: &contracts.RemoteError{Code: BindingLost, Class: class}}, nil
		}
		if s.haepariLost != 0 && s.focus != Hidden {
			class := s.haepariLostState
			s.haepariLost, s.haepariPending = 0, false
			s.seenResyncEpoch[domain.ToolHaepari] = b.tool(domain.ToolHaepari).resyncEpoch
			b.mu.Unlock()
			return Frame{Type: "snapshot", Tool: domain.ToolHaepari, Source: HaepariChangesDataKey,
				State: string(class), Error: &contracts.RemoteError{Code: BindingLost, Class: class}}, nil
		}
		if s.sorageLost != 0 && s.focus != Hidden {
			class := s.sorageLostState
			s.sorageLost, s.soragePending = 0, false
			s.seenResyncEpoch[domain.ToolSorage] = b.tool(domain.ToolSorage).resyncEpoch
			b.mu.Unlock()
			return Frame{Type: "snapshot", Tool: domain.ToolSorage, Source: SorageChangesDataKey,
				State: string(class), Error: &contracts.RemoteError{Code: BindingLost, Class: class}}, nil
		}
		var item entry
		var recoverTool domain.ToolID
		switch {
		case len(s.fresh) > 0:
			item = s.fresh[0]
			s.fresh[0], s.fresh = entry{}, s.fresh[1:]
		case len(s.queue) > 0:
			item = s.queue[0]
			s.queue[0], s.queue = entry{}, s.queue[1:]
		case len(s.baselines) > 0:
			item = s.baselines[0]
			s.baselines[0], s.baselines = entry{}, s.baselines[1:]
		default:
			for tool, started := range s.recover {
				recoverTool = tool
				delete(s.recover, tool)
				if started {
					for _, source := range s.sources {
						if source.Tool == tool && s.matches(source) {
							item = entry{source: source, kind: "resync", era: b.tool(tool).resyncEpoch}
							s.recover[tool] = false
							break
						}
					}
				}
				break
			}
		}
		valid := item.kind != "" && s.focus != Hidden && s.matches(item.source) &&
			item.era == b.tool(item.source.Tool).resyncEpoch
		delivery := s.sources[item.source.Key]
		b.mu.Unlock()
		if valid {
			item.source = delivery
			frame, ok := s.project(item)
			if ok && item.source.permits(s.ctx, s.viewer) {
				b.mu.Lock()
				// A registration or visibility change can race the ownership lookup.
				current := s.focus != Hidden && s.matches(item.source) && item.era == b.tool(item.source.Tool).resyncEpoch
				if current && item.value.Podway != nil && item.value.Podway.data != nil {
					latest := b.tool(item.source.Tool).snapshots[item.source.snapshotKey()].value.Podway
					current = latest != nil && latest.lineage == item.value.Podway.lineage
				}
				if current {
					tool := item.source.Tool
					switch {
					case frame.Type == "resync":
						s.seenResyncEpoch[tool] = item.era
					case s.seenResyncEpoch[tool] < item.era:
						s.fresh = slices.Insert(s.fresh, 0, item)
						s.seenResyncEpoch[tool] = item.era
						frame = Frame{Type: "resync", Tool: tool, Source: item.source.DataKey}
					case frame.Type == "snapshot":
						delete(s.repair, item.source.Key)
					}
					// A cursor covers all tools. Hold it while any tool owes a
					// replacement snapshot, even when another tool is healthy.
					if len(s.recover) != 0 || len(s.repair) != 0 {
						frame.Cursor = ""
					}
				}
				b.mu.Unlock()
				if current {
					return frame, nil
				}
			}
			continue
		}
		if recoverTool != "" {
			s.rebuild(recoverTool)
			continue
		}
		if item.kind != "" {
			continue
		}
		select {
		case <-s.ctx.Done():
		case <-s.wake:
		}
	}
}

func (s *Subscription) rebuild(tool domain.ToolID) {
	b := s.broker
	b.mu.Lock()
	visible := s.visible
	era := b.tool(tool).resyncEpoch
	var sources []Source
	for _, source := range s.sources {
		if source.Tool == tool && s.focus != Hidden && s.matches(source) {
			sources = append(sources, source)
		}
	}
	b.mu.Unlock()
	for _, source := range sources {
		if !source.permits(visible, s.viewer) || !resourceFilter(source).owned(visible, s.viewer) {
			continue
		}
		b.mu.Lock()
		if era != b.tool(tool).resyncEpoch || s.visible != visible || visible.Err() != nil || s.recover[tool] {
			b.mu.Unlock()
			continue
		}
		if source.Podway != nil {
			s.repair[source.Key] = true
			s.dropBeforeSnapshot(source)
			s.fresh = append(s.fresh, b.podwayBaseline(source))
			b.mu.Unlock()
			continue
		}
		if item, ok := b.tool(tool).snapshots[source.snapshotKey()]; ok && source.ResourceStream &&
			item.value.serviceState != "" && s.matches(item.source) {
			// A busy or stopped resource stream is not read again: its cached
			// state is the current one.
			s.repair[source.Key] = true
			s.dropBeforeSnapshot(source)
			item.seq = 0
			s.fresh = append(s.fresh, item)
			b.mu.Unlock()
			continue
		}
		if source.Mode == "poll" {
			if node := b.nodes[source.Key]; node != nil && node.running && b.canPoll(source) {
				s.repair[source.Key] = true
				s.waiting[source.Key] = era
			} else if item, ok := b.tool(tool).snapshots[source.snapshotKey()]; ok && s.matches(item.source) {
				s.repair[source.Key] = true
				s.dropBeforeSnapshot(source)
				item.seq = 0
				s.fresh = append(s.fresh, item)
			}
			b.mu.Unlock()
			continue
		}
		s.repair[source.Key] = true
		b.mu.Unlock()

		ctx, cancel := context.WithTimeout(visible, 5*time.Second)
		value, err := source.Read(ctx, "")
		cancel()
		if err != nil {
			continue
		}
		b.mu.Lock()
		if era == b.tool(tool).resyncEpoch && s.visible == visible && visible.Err() == nil && !s.recover[tool] {
			s.dropBeforeSnapshot(source)
			s.fresh = append(s.fresh, entry{source: source, kind: "snapshot", value: value, era: era})
		}
		b.mu.Unlock()
	}
}

// The accepted recovery snapshot supersedes this source's queued records.
// The broker lock makes this cut atomic with publication.
func (s *Subscription) dropBeforeSnapshot(source Source) {
	s.queue = slices.DeleteFunc(s.queue, func(item entry) bool {
		return item.source.snapshotKey() == source.snapshotKey() && (item.kind == "event" || item.kind == "snapshot")
	})
}

func (b *Broker) canPoll(source Source) bool {
	for _, sub := range b.subs {
		for _, other := range sub.sources {
			if other.DataKey == source.DataKey && other.Mode != "poll" {
				return false
			}
		}
	}
	return true
}

func (s *Subscription) project(item entry) (Frame, bool) {
	source := item.source
	remote := s.viewer.Origin == Remote
	if !source.permits(s.ctx, s.viewer) {
		return Frame{}, false
	}
	filter := resourceFilter(source)
	frame := Frame{Type: item.kind, Tool: source.Tool, Source: source.DataKey}
	if item.seq != 0 {
		frame.Cursor = s.broker.id + "." + strconv.FormatUint(item.seq, 10)
	}
	if source.Mulgae != nil && item.kind != "resync" && item.kind != "incompatible" {
		// Each ingress projects its own closed DTO, terminal reads included.
		// A stale entry keeps the last data and its original observed_at.
		value := item.value
		if value.dataKey != "" {
			frame.Source = value.dataKey
		}
		frame.State = value.mulgaeState
		if !value.observedAt.IsZero() {
			frame.ObservedAt = new(value.observedAt)
		}
		if value.mulgaeFailure != nil {
			frame.Error = new(*value.mulgaeFailure)
		}
		if value.Read != nil {
			data, err := contracts.EventReadData(*value.Read, remote)
			if err != nil {
				return Frame{}, false
			}
			frame.Data = data
		}
		return frame, frame.State != ""
	}
	if state := item.value.serviceState; state != "" && item.kind != "resync" && item.kind != "incompatible" {
		// A data-free service state, such as busy or unavailable.
		frame.Type, frame.State = "snapshot", state
		if failure := item.value.serviceFailure; failure != nil {
			frame.Error = new(*failure)
		}
		return frame, filter.owned(s.ctx, s.viewer)
	}
	if item.kind == "resync" || item.kind == "incompatible" || source.InvalidationOnly {
		frame.LibraryPolicyChanged = item.value.LibraryPolicyChanged
		if source.Tool == domain.ToolHaepari && source.InvalidationOnly && (item.kind == "snapshot" || item.kind == "event") {
			frame.State = "current" // Re-read the observed lists.
		}
		return frame, filter.owned(s.ctx, s.viewer)
	}

	value := item.value
	if observation := value.Podway; observation != nil {
		if observation.data != nil {
			if !source.Podway.live(s.ctx) {
				return Frame{}, false
			}
			data, err := contracts.RequestObject(observation.data)
			if err != nil {
				return Frame{}, false
			}
			frame.Data, frame.Observe, frame.DAG = data, slices.Clone(observation.observe), slices.Clone(observation.dag)
			frame.ObservedAt = new(observation.observedAt)
		}
		frame.WorktreeRef, frame.State = source.Podway.Ref, observation.state
		if observation.failure != nil {
			frame.Error = new(*observation.failure)
		}
		return frame, true
	}
	if source.Gaori != nil {
		// The missing-target frame carries only the previously selected ref and status.
		if (value.gaoriState != "target_missing" || value.Read != nil) && !source.Gaori.Target.WorktreeValid() {
			return Frame{}, false
		}
		frame.WorktreeRef = anchors.Ref(source.Resource)
		frame.State, frame.ObservedAt = value.gaoriState, new(value.observedAt)
		if value.Read != nil {
			data, err := contracts.EventReadData(*value.Read, remote)
			if err != nil {
				return Frame{}, false
			}
			frame.Data = data
		}
		return frame, frame.State != ""
	}
	if source.Sanho != nil {
		if (value.sanhoState != "target_missing" || value.Read != nil) && !source.Sanho.Target.WorktreeValid() {
			return Frame{}, false
		}
		frame.WorktreeRef = source.Sanho.Ref
		frame.State, frame.ObservedAt = value.sanhoState, new(value.observedAt)
		if value.sanhoFailure != nil {
			frame.Error = new(*value.sanhoFailure)
		}
		if value.Read != nil {
			data, err := contracts.EventReadData(*value.Read, remote)
			if err != nil {
				return Frame{}, false
			}
			frame.Data = data
		}
		return frame, frame.State != ""
	}
	var native, data map[string]any
	var err error
	if len(value.Native) > 0 {
		native, err = contracts.RequestObject(value.Native)
		if err != nil {
			return Frame{}, false
		}
	}
	if value.Read != nil {
		data, err = contracts.EventReadData(*value.Read, remote)
	} else if !remote {
		data = native
	}
	if err != nil || data == nil {
		return Frame{}, false
	}
	filter.scan(native)
	filter.scan(data)
	if !filter.owned(s.ctx, s.viewer) {
		return Frame{}, false
	}
	if source.Tool == domain.ToolHaepari && value.Read == nil {
		data, err = contracts.ProjectHaepariEvent(data)
		if err != nil {
			return Frame{}, false
		}
	}
	frame.Data = filter.clean(data).(map[string]any)
	return frame, true
}

type eventFilter struct {
	source  Source
	private map[string]bool
	handles map[string]bool
	invalid bool
}

func resourceFilter(source Source) *eventFilter {
	filter := &eventFilter{source: source, private: make(map[string]bool), handles: make(map[string]bool)}
	for key, value := range source.ResourceParams {
		filter.scanField(key, value)
	}
	return filter
}

var fieldSeparators = strings.NewReplacer("_", "", "-", "")

func fieldName(name string) string {
	return strings.ToLower(fieldSeparators.Replace(name))
}

func (f *eventFilter) privateField(name string) bool {
	key := fieldName(name)
	switch key {
	case "grantid", "lockrequestid", "requestkey", "mutationkey", "plantoken", "pagetoken", "token",
		"authorization", "cookie", "setcookie", "secret", "clientsecret", "password", "privatekey",
		"apikey", "credential", "credentials", "accesstoken", "refreshtoken", "bearertoken", "principalref":
		return true
	case "requestid":
		return f.source.Tool == domain.ToolHaepari
	case "actoremail", "publicationurl", "docsrepourl":
		return f.source.Tool == domain.ToolSanho
	}
	for _, suffix := range []string{"credential", "credentials", "token", "password", "grantid", "requestkey", "mutationkey"} {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

func (f *eventFilter) principalField(name string) bool {
	key := fieldName(name)
	switch key {
	case "handle", "handleid", "principalhandle", "principalhandleid", "rendersessionid", "rendersessionref":
		return true
	}
	for _, field := range f.source.PrincipalFields {
		if fieldName(field) == key {
			return true
		}
	}
	return false
}

var scopedRef = regexp.MustCompile(`(?i)aq:[a-z0-9-]+:(?:render-session|principal-handle):([a-z0-9][a-z0-9._-]*)`)

func (f *eventFilter) handle(value string) {
	if match := scopedRef.FindStringSubmatch(value); match != nil {
		value = match[1]
	}
	if value == "" || len(value) > 512 || len(f.handles) >= 128 && !f.handles[value] {
		f.invalid = true
		return
	}
	f.handles[value] = true
}

func (f *eventFilter) scan(value any) {
	switch doc := value.(type) {
	case map[string]any:
		for key, item := range doc {
			f.scanField(key, item)
		}
	case []any:
		for _, item := range doc {
			f.scan(item)
		}
	case string:
		for _, match := range scopedRef.FindAllStringSubmatch(unescape(doc), -1) {
			f.handle(match[1])
		}
	}
}

func (f *eventFilter) scanField(key string, item any) {
	if f.privateField(key) {
		f.collectPrivate(item)
		return
	}
	if f.principalField(key) && item != nil {
		handle, ok := item.(string)
		if !ok {
			f.invalid = true
			return
		}
		f.handle(handle)
	}
	f.scan(item)
	f.scan(key)
}

func (f *eventFilter) owned(ctx context.Context, viewer Viewer) bool {
	if f.invalid {
		return false
	}
	for handle := range f.handles {
		if f.source.Owns == nil || !f.source.Owns(ctx, viewer, handle) {
			return false
		}
	}
	return true
}

func (f *eventFilter) collectPrivate(value any) {
	switch v := value.(type) {
	case string:
		if v != "" {
			if len(f.private) >= 128 && !f.private[v] {
				f.invalid = true
				return
			}
			f.private[v] = true
		}
	case json.Number:
		f.collectPrivate(string(v))
	case map[string]any:
		for _, child := range v {
			f.collectPrivate(child)
		}
	case []any:
		for _, child := range v {
			f.collectPrivate(child)
		}
	}
}

func unescape(value string) string {
	for range 2 {
		decoded, err := url.PathUnescape(value)
		if err != nil || decoded == value {
			break
		}
		value = decoded
	}
	return value
}

func (f *eventFilter) hasPrivateValue(value string) bool {
	decoded := unescape(value)
	for private := range f.private {
		if strings.Contains(decoded, private) || strings.Contains(value, private) {
			return true
		}
	}
	return false
}

func (f *eventFilter) safe(value string) bool {
	decoded := unescape(value)
	if contracts.ContainsAbsolutePath(decoded) || contracts.IsPrivateRef(value) {
		return false
	}
	return !f.hasPrivateValue(value)
}

func (f *eventFilter) safeSorageProse(value string) (string, bool) {
	if contracts.IsPrivateRef(value) || f.hasPrivateValue(value) {
		return "", false
	}
	cleaned := contracts.RedactHostPaths(value)
	if contracts.ContainsHostPath(cleaned) || f.hasPrivateValue(cleaned) {
		return "", false
	}
	return cleaned, true
}

func (f *eventFilter) clean(value any) any {
	switch doc := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(doc))
		for key, item := range doc {
			if !f.privateField(key) && f.safe(key) {
				if str, ok := item.(string); ok {
					if f.source.Tool == domain.ToolSorage && contracts.IsSorageProseField(key) {
						if cleaned, safe := f.safeSorageProse(str); safe {
							out[key] = cleaned
						}
					} else if f.safe(str) {
						out[key] = str
					}
				} else {
					out[key] = f.clean(item)
				}
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(doc))
		for _, item := range doc {
			if str, ok := item.(string); !ok || f.safe(str) {
				out = append(out, f.clean(item))
			}
		}
		return out
	default:
		return doc
	}
}
