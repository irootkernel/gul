package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"modernc.org/sqlite"
)

type readMetrics struct {
	mu                   sync.Mutex
	queries, rows, bytes int
	scoped               bool
}
type meteredDriver struct {
	base    driver.Driver
	metrics *readMetrics
}

func (d meteredDriver) Open(name string) (driver.Conn, error) {
	c, e := d.base.Open(name)
	if e != nil {
		return nil, e
	}
	return meteredConn{Conn: c, m: d.metrics}, nil
}

type meteredConn struct {
	driver.Conn
	m *readMetrics
}

func (c meteredConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	rows, e := c.Conn.(driver.QueryerContext).QueryContext(ctx, q, args)
	if e != nil {
		return nil, e
	}
	c.m.mu.Lock()
	c.m.queries++
	c.m.scoped = c.m.scoped && strings.Contains(q, "WHERE p.subject_id=? AND p.session_id=?")
	c.m.mu.Unlock()
	return meteredRows{Rows: rows, m: c.m}, nil
}

type meteredRows struct {
	driver.Rows
	m *readMetrics
}

func (r meteredRows) Next(values []driver.Value) error {
	e := r.Rows.Next(values)
	if e != nil {
		return e
	}
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	r.m.rows++
	for _, v := range values {
		switch value := v.(type) {
		case string:
			r.m.bytes += len(value)
		case []byte:
			r.m.bytes += len(value)
		case int64:
			r.m.bytes += 8
		case float64:
			r.m.bytes += 8
		case bool:
			r.m.bytes++
		case time.Time:
			r.m.bytes += len(value.Format(time.RFC3339Nano))
		}
	}
	return nil
}

func TestActorDirectQueriesStayBoundedWithTenActiveAndAccumulatedClosedHistory(t *testing.T) {
	s, _ := openTestStore(t)
	binding := observationBinding(t, s)
	repo := s.Engine()
	now := time.Now().UTC()
	if e := repo.Commit(t.Context(), binding.SubjectID, binding.SessionID, engine.Batch{Snapshot: provider.Snapshot{Active: true, At: now}, Health: "READY", TimelineCursor: "0", EventCursor: "1", Items: []provider.Item{{Cursor: "1", TurnID: "seed", Kind: "assistant", Text: strings.Repeat("한🦊", 10000), At: now}}}); e != nil {
		t.Fatal(e)
	}
	tx, e := s.writer.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	var active []string
	for i := 0; i < 510; i++ {
		id := "actor-dataset-" + strconv.Itoa(i)
		if i < 10 {
			active = append(active, id)
		}
		for _, q := range []string{
			"INSERT INTO direct_session_presentations SELECT subject_id,?,workspace_id,?,hidden FROM direct_session_presentations WHERE session_id=?",
			"INSERT INTO primary_session_bindings SELECT subject_id,?,workspace_id,?,controller_binding_id,provider_session_id,configuration_json,observed_at FROM primary_session_bindings WHERE session_id=?",
		} {
			if _, e = tx.ExecContext(t.Context(), q, id, id, binding.SessionID); e != nil {
				t.Fatal(e)
			}
		}
		if _, e = tx.ExecContext(t.Context(), "INSERT INTO engine_snapshots SELECT subject_id,?,lifecycle,health,revision,timeline_cursor,event_cursor,pending_approvals,?,?,observed_at FROM engine_snapshots WHERE session_id=?", id, i < 10, func() string {
			if i < 10 {
				return ""
			}
			return now.Format(time.RFC3339Nano)
		}(), binding.SessionID); e != nil {
			t.Fatal(e)
		}
		if _, e = tx.ExecContext(t.Context(), "INSERT INTO conversation_items SELECT subject_id,?,cursor,turn_id,kind,content,artifact_json,occurred_at FROM conversation_items WHERE session_id=?", id, binding.SessionID); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	metrics := &readMetrics{scoped: true}
	name := fmt.Sprintf("gul-actor-meter-%d", time.Now().UnixNano())
	sql.Register(name, meteredDriver{base: &sqlite.Driver{}, metrics: metrics})
	// Reuse the exact store DSN and real SQLite driver; count rows and values
	// returned by the SQL driver, never infer physical disk I/O from byte totals.
	measured, e := sql.Open(name, databaseURL(s.path, false))
	if e != nil {
		t.Fatal(e)
	}
	defer measured.Close()
	original := s.reader
	s.reader = measured
	defer func() { s.reader = original }()
	start := time.Now()
	for repeat := 0; repeat < 20; repeat++ {
		for _, id := range active {
			got, e := repo.Get(t.Context(), binding.SubjectID, id)
			if e != nil || len([]rune(got.Preview)) != 200 {
				t.Fatalf("bounded actor Get: %v %v", got, e)
			}
		}
	}
	elapsed := time.Since(start)
	metrics.mu.Lock()
	defer metrics.mu.Unlock()
	if metrics.queries != 200 || metrics.rows != 200 || metrics.bytes > 400000 || !metrics.scoped {
		t.Fatalf("unbounded direct reads: queries=%d rows=%d bytes=%d scoped=%v", metrics.queries, metrics.rows, metrics.bytes, metrics.scoped)
	}
	report, _ := json.Marshal(map[string]any{"active_sessions": 10, "closed_sessions": 500, "repeated_gets": 200, "sql_queries": metrics.queries, "returned_rows": metrics.rows, "returned_value_bytes": metrics.bytes, "duration_ms": elapsed.Milliseconds(), "physical_disk_io": "not measured"})
	t.Log(string(report))
}
