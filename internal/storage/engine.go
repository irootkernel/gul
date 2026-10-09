package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/observation"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/session"
)

type EngineRepository struct{ store *Store }

func (s *Store) Engine() EngineRepository { return EngineRepository{s} }
func (r EngineRepository) Bindings(ctx context.Context) ([]session.Binding, error) {
	return r.store.Presentation().BoundSessions(ctx)
}
func (r EngineRepository) Binding(ctx context.Context, subject, id string) (session.Binding, error) {
	return r.store.Presentation().Binding(ctx, subject, id)
}
func (r EngineRepository) List(ctx context.Context, subject string) ([]engine.Summary, error) {
	rows, err := r.store.reader.QueryContext(ctx, `SELECT p.session_id,p.workspace_id,p.display_name,p.hidden,
EXISTS(SELECT 1 FROM direct_session_favorites f WHERE f.subject_id=p.subject_id AND f.session_id=p.session_id),
COALESCE(m.mode,'unknown'),COALESCE(e.lifecycle,''),COALESCE(e.health,'OFFLINE'),COALESCE(e.revision,'0'),
COALESCE(e.timeline_cursor,'0'),COALESCE(e.event_cursor,'0'),COALESCE(e.pending_approvals,0),COALESCE(e.active,0),COALESCE(e.closed_at,''),COALESCE(e.observed_at,''),
COALESCE((SELECT content FROM conversation_items c WHERE c.subject_id=p.subject_id AND c.session_id=p.session_id ORDER BY length(c.cursor) DESC,c.cursor DESC LIMIT 1),''),
EXISTS(SELECT 1 FROM submit_attempts a WHERE a.subject_id=p.subject_id AND a.session_id=p.session_id AND a.state='manual'),
EXISTS(SELECT 1 FROM conversation_items c WHERE c.subject_id=p.subject_id AND c.session_id=p.session_id AND (length(c.cursor)>length(COALESCE((SELECT cursor FROM session_read_marks rm WHERE rm.subject_id=p.subject_id AND rm.session_id=p.session_id),'0')) OR (length(c.cursor)=length(COALESCE((SELECT cursor FROM session_read_marks rm WHERE rm.subject_id=p.subject_id AND rm.session_id=p.session_id),'0')) AND c.cursor>COALESCE((SELECT cursor FROM session_read_marks rm WHERE rm.subject_id=p.subject_id AND rm.session_id=p.session_id),'0')))),
COALESCE((SELECT MAX(occurred_at) FROM conversation_items c WHERE c.subject_id=p.subject_id AND c.session_id=p.session_id),'')
FROM direct_session_presentations p JOIN primary_session_bindings b USING(subject_id,session_id)
LEFT JOIN session_modes m USING(subject_id,session_id) LEFT JOIN engine_snapshots e USING(subject_id,session_id)
WHERE p.subject_id=? ORDER BY e.observed_at DESC,p.session_id`, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []engine.Summary{}
	for rows.Next() {
		s := engine.Summary{SubjectID: subject}
		var revision, closed, at, lastActivity string
		if err = rows.Scan(&s.ID, &s.WorkspaceID, &s.Name, &s.Archived, &s.Favorite, &s.Mode, &s.Snapshot.Lifecycle, &s.Health, &revision, &s.TimelineCursor, &s.EventCursor, &s.Snapshot.Pending, &s.Snapshot.Active, &closed, &at, &s.Preview, &s.ManualResolution, &s.Unread, &lastActivity); err != nil {
			return nil, err
		}
		s.Snapshot.Revision, err = strconv.ParseUint(revision, 10, 64)
		if err != nil {
			return nil, err
		}
		s.Snapshot.Closed = closed != ""
		s.Snapshot.Mode = s.Mode
		s.Snapshot.Head = revision
		if at != "" {
			s.Snapshot.At, err = time.Parse(time.RFC3339Nano, at)
			if err != nil {
				return nil, err
			}
		}
		if lastActivity != "" {
			s.LastActivity, err = time.Parse(time.RFC3339Nano, lastActivity)
			if err != nil {
				return nil, err
			}
		}
		chars := []rune(s.Preview)
		if len(chars) > 200 {
			s.Preview = string(chars[:200])
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastActivity.After(out[j].LastActivity) })
	return out, rows.Err()
}
func (r EngineRepository) Get(ctx context.Context, subject, id string) (engine.Summary, error) {
	all, err := r.List(ctx, subject)
	if err != nil {
		return engine.Summary{}, err
	}
	for _, s := range all {
		if s.ID == id {
			return s, nil
		}
	}
	return engine.Summary{}, engine.ErrNotFound
}

func (r EngineRepository) Commit(ctx context.Context, subject, id string, b engine.Batch) error {
	if !observation.Cursor(b.TimelineCursor).Valid() || !observation.Cursor(b.EventCursor).Valid() || b.Snapshot.At.IsZero() {
		return engine.ErrInvalid
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM primary_session_bindings WHERE subject_id=? AND session_id=?`, subject, id).Scan(&exists); err != nil {
		return err
	}
	if exists != 1 {
		return engine.ErrNotFound
	}
	for _, i := range b.Items {
		if !observation.Cursor(i.Cursor).Valid() || !utf8.ValidString(i.Text) || len(i.Text) > provider.MaximumInline || i.At.IsZero() || (i.Kind != "user" && i.Kind != "assistant") {
			return engine.ErrInvalid
		}
		var artifact any
		if i.Artifact != nil {
			data, e := json.Marshal(i.Artifact)
			if e != nil {
				return e
			}
			artifact = string(data)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO conversation_items VALUES (?,?,?,?,?,?,?,?) ON CONFLICT(subject_id,session_id,cursor) DO NOTHING`, subject, id, i.Cursor, i.TurnID, i.Kind, i.Text, artifact, timestamp(i.At)); err != nil {
			return err
		}
	}
	for _, a := range b.Activities {
		data, e := json.Marshal(a)
		if e != nil || len(data) > 32768 {
			return engine.ErrInvalid
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO activity_events VALUES (?,?,?,?,?,?,?) ON CONFLICT(subject_id,session_id,cursor) DO NOTHING`, subject, id, a.Cursor, a.TurnID, a.Kind, string(data), timestamp(a.At)); err != nil {
			return err
		}
	}
	var closed any
	if b.Snapshot.Closed {
		closed = timestamp(b.Snapshot.At)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO engine_snapshots VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET lifecycle=excluded.lifecycle,health=excluded.health,revision=excluded.revision,timeline_cursor=excluded.timeline_cursor,event_cursor=excluded.event_cursor,pending_approvals=excluded.pending_approvals,active=excluded.active,closed_at=COALESCE(engine_snapshots.closed_at,excluded.closed_at),observed_at=excluded.observed_at`, subject, id, b.Snapshot.Lifecycle, b.Health, strconv.FormatUint(b.Snapshot.Revision, 10), b.TimelineCursor, b.EventCursor, b.Snapshot.Pending, b.Snapshot.Active, closed, timestamp(b.Snapshot.At)); err != nil {
		return err
	}
	if b.Snapshot.Mode != "" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO session_modes VALUES (?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET mode=excluded.mode`, subject, id, b.Snapshot.Mode); err != nil {
			return err
		}
	}
	// Keep the most recent 30 turns' activity; conversation retention is separate.
	if _, err = tx.ExecContext(ctx, `DELETE FROM activity_events WHERE subject_id=? AND session_id=? AND turn_id NOT IN (SELECT turn_id FROM activity_events WHERE subject_id=? AND session_id=? GROUP BY turn_id ORDER BY MAX(occurred_at) DESC LIMIT 30)`, subject, id, subject, id); err != nil {
		return err
	}
	if _, err = allocateNotification(ctx, tx, subject, id, "engine", b.Snapshot.At); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "COMMIT")
	return err
}
func (r EngineRepository) Conversation(ctx context.Context, subject, id, before, after string, limit int) (engine.Page, error) {
	if limit < 1 || limit > 100 || before != "" && !observation.Cursor(before).Valid() || after != "" && !observation.Cursor(after).Valid() || before != "" && after != "" {
		return engine.Page{}, engine.ErrInvalid
	}
	if _, err := r.Binding(ctx, subject, id); err != nil {
		return engine.Page{}, engine.ErrNotFound
	}
	q := `SELECT cursor,turn_id,kind,content,artifact_json,occurred_at FROM conversation_items WHERE subject_id=? AND session_id=?`
	args := []any{subject, id}
	if before != "" {
		q += ` AND (length(cursor)<length(?) OR (length(cursor)=length(?) AND cursor<?))`
		args = append(args, before, before, before)
	}
	if after != "" {
		q += ` AND (length(cursor)>length(?) OR (length(cursor)=length(?) AND cursor>?))`
		args = append(args, after, after, after)
	}
	q += ` ORDER BY length(cursor) DESC,cursor DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.store.reader.QueryContext(ctx, q, args...)
	if err != nil {
		return engine.Page{}, err
	}
	defer rows.Close()
	p := engine.Page{Items: []provider.Item{}}
	for rows.Next() {
		var i provider.Item
		var text, artifact sql.NullString
		var at string
		if err = rows.Scan(&i.Cursor, &i.TurnID, &i.Kind, &text, &artifact, &at); err != nil {
			return p, err
		}
		i.Text = text.String
		if artifact.Valid {
			if err = json.Unmarshal([]byte(artifact.String), &i.Artifact); err != nil {
				return p, err
			}
		}
		i.At, err = time.Parse(time.RFC3339Nano, at)
		if err != nil {
			return p, err
		}
		p.Items = append(p.Items, i)
	}
	if err = rows.Err(); err != nil {
		return p, err
	}
	if len(p.Items) > limit {
		p.Items = p.Items[:limit]
		p.Before = p.Items[limit-1].Cursor
	}
	if len(p.Items) > 0 {
		p.After = p.Items[0].Cursor
	}
	return p, nil
}
func (r EngineRepository) Prune(ctx context.Context, now time.Time, retention time.Duration) error {
	if retention <= 0 {
		return errors.New("invalid conversation retention")
	}
	_, err := r.store.writer.ExecContext(ctx, `DELETE FROM conversation_items WHERE EXISTS (SELECT 1 FROM engine_snapshots e WHERE e.subject_id=conversation_items.subject_id AND e.session_id=conversation_items.session_id AND e.closed_at IS NOT NULL AND e.closed_at<?)`, timestamp(now.Add(-retention)))
	return err
}

var _ engine.Repository = EngineRepository{}

func (r EngineRepository) MarkRead(ctx context.Context, subject, id string) (bool, error) {
	result, err := r.store.writer.ExecContext(ctx, `INSERT INTO session_read_marks(subject_id,session_id,cursor)
 SELECT ?,?,cursor FROM conversation_items WHERE subject_id=? AND session_id=? ORDER BY length(cursor) DESC,cursor DESC LIMIT 1
 ON CONFLICT(subject_id,session_id) DO UPDATE SET cursor=excluded.cursor WHERE length(excluded.cursor)>length(session_read_marks.cursor) OR (length(excluded.cursor)=length(session_read_marks.cursor) AND excluded.cursor>session_read_marks.cursor)`, subject, id, subject, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}
