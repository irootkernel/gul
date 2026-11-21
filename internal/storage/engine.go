package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	typedobservation "github.com/rootkernel/gul/internal/provider/observation"
	"github.com/rootkernel/gul/internal/workspace"
)

type EngineRepository struct{ store *Store }

func (s *Store) Engine() EngineRepository { return EngineRepository{s} }
func (r EngineRepository) Bindings(ctx context.Context) ([]bindingmodel.Binding, error) {
	return r.store.Presentation().BoundSessions(ctx)
}
func (r EngineRepository) Binding(ctx context.Context, subject, id string) (bindingmodel.Binding, error) {
	return r.store.Presentation().Binding(ctx, subject, id)
}
func (r EngineRepository) List(ctx context.Context, subject string) ([]engine.Summary, error) {
	return r.summaries(ctx, subject, "")
}
func (r EngineRepository) summaries(ctx context.Context, subject, id string) ([]engine.Summary, error) {
	query := `SELECT p.session_id,p.workspace_id,p.display_name,p.hidden,
EXISTS(SELECT 1 FROM direct_session_favorites f WHERE f.subject_id=p.subject_id AND f.session_id=p.session_id),
COALESCE(f.creation_mode,'unknown'),COALESCE(e.lifecycle,''),COALESCE(e.health,'OFFLINE'),COALESCE(e.revision,'0'),
COALESCE(e.timeline_cursor,'0'),COALESCE(e.event_cursor,'0'),COALESCE(e.pending_approvals,0),COALESCE(e.active,0),COALESCE(e.closed_at,''),COALESCE(e.observed_at,''),
COALESCE((SELECT substr(content,1,200) FROM conversation_items c WHERE c.subject_id=p.subject_id AND c.session_id=p.session_id ORDER BY length(c.cursor) DESC,c.cursor DESC LIMIT 1),''),
EXISTS(SELECT 1 FROM submit_attempts a WHERE a.subject_id=p.subject_id AND a.session_id=p.session_id AND a.state='manual'),
EXISTS(SELECT 1 FROM conversation_items c WHERE c.subject_id=p.subject_id AND c.session_id=p.session_id AND (length(c.cursor)>length(COALESCE((SELECT cursor FROM session_read_marks rm WHERE rm.subject_id=p.subject_id AND rm.session_id=p.session_id),'0')) OR (length(c.cursor)=length(COALESCE((SELECT cursor FROM session_read_marks rm WHERE rm.subject_id=p.subject_id AND rm.session_id=p.session_id),'0')) AND c.cursor>COALESCE((SELECT cursor FROM session_read_marks rm WHERE rm.subject_id=p.subject_id AND rm.session_id=p.session_id),'0')))),
COALESCE((SELECT occurred_at FROM conversation_items c WHERE c.subject_id=p.subject_id AND c.session_id=p.session_id ORDER BY occurred_at DESC LIMIT 1),''),
COALESCE(f.requested_access,''),COALESCE(f.effective_access,''),COALESCE(f.attention,0),COALESCE(f.history_status,'pending'),COALESCE(f.timeline_head,''),
EXISTS(SELECT 1 FROM creation_attempt_details d WHERE d.subject_id=p.subject_id AND d.session_id=p.session_id AND d.initial_input_unavailable=1),
COALESCE(o.closing,0),COALESCE(o.signature,''),COALESCE(o.progress_at,''),COALESCE(o.attention,0)
FROM direct_session_presentations p JOIN primary_session_bindings b USING(subject_id,session_id)
LEFT JOIN session_foundation f USING(subject_id,session_id) LEFT JOIN engine_snapshots e USING(subject_id,session_id)
LEFT JOIN v2_close_observations o USING(subject_id,session_id)
WHERE p.subject_id=?`
	args := []any{subject}
	if id != "" {
		query += ` AND p.session_id=?`
		args = append(args, id)
	}
	query += ` ORDER BY e.observed_at DESC,p.session_id`
	rows, err := r.store.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []engine.Summary{}
	for rows.Next() {
		s := engine.Summary{SubjectID: subject}
		var revision, closed, at, lastActivity, progressAt string
		var closeAttention bool
		if err = rows.Scan(&s.ID, &s.WorkspaceID, &s.Name, &s.Archived, &s.Favorite, &s.Mode, &s.Snapshot.Lifecycle, &s.Health, &revision, &s.TimelineCursor, &s.EventCursor, &s.Snapshot.Pending, &s.Snapshot.Active, &closed, &at, &s.Preview, &s.ManualResolution, &s.Unread, &lastActivity, &s.Snapshot.RequestedAccess, &s.Snapshot.EffectiveAccess, &s.Snapshot.Attention, &s.HistoryStatus, &s.TimelineHead, &s.InitialInputUnavailable, &s.Snapshot.Closing, &s.Snapshot.CloseProgressSignature, &progressAt, &closeAttention); err != nil {
			return nil, err
		}
		s.Snapshot.Revision, err = strconv.ParseUint(revision, 10, 64)
		if err != nil {
			return nil, err
		}
		s.Snapshot.Attention = s.Snapshot.Attention || closeAttention
		if progressAt != "" {
			s.Snapshot.CloseProgressAt, err = time.Parse(time.RFC3339Nano, progressAt)
			if err != nil {
				return nil, err
			}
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
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastActivity.After(out[j].LastActivity) })
	return out, rows.Err()
}
func (r EngineRepository) Get(ctx context.Context, subject, id string) (result engine.Summary, err error) {
	started := r.store.nativeM2D4NowNS()
	defer func() { r.store.nativeM2D4ObserveActorGet(subject, id, started, r.store.nativeM2D4NowNS(), err) }()
	if id == "" {
		return engine.Summary{}, engine.ErrNotFound
	}
	rows, err := r.summaries(ctx, subject, id)
	if err != nil {
		return engine.Summary{}, err
	}
	if len(rows) != 1 {
		return engine.Summary{}, engine.ErrNotFound
	}
	return rows[0], nil
}

func (r EngineRepository) Commit(ctx context.Context, subject, id string, b engine.Batch) error {
	if len(b.TimelineCursor) > 2048 || !utf8.ValidString(b.TimelineCursor) || (!b.HistoryOnly && (!b.PreserveEventCursor && !typedobservation.Cursor(b.EventCursor).Valid() || b.Snapshot.At.IsZero())) {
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
	if b.BindingID != "" {
		var current string
		if err := tx.QueryRowContext(ctx, `SELECT controller_binding_id FROM primary_session_bindings WHERE subject_id=? AND session_id=?`, subject, id).Scan(&current); err != nil {
			return err
		}
		if current != b.BindingID {
			return engine.ErrConflict
		}
	}
	if !b.HistoryOnly {
		// Terminal authority is monotonic. A late preterminal observation may
		// share the same Run revision, but must not restore closing or attention.
		var closedAt sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT closed_at FROM engine_snapshots WHERE subject_id=? AND session_id=?`, subject, id).Scan(&closedAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if closedAt.Valid && !b.Snapshot.Closed {
			return errors.Join(engine.ErrConflict, engine.ErrClosedSnapshot)
		}
	}
	if b.PreserveEventCursor && !b.HistoryOnly {
		// Read under the same writer transaction as the snapshot update. A
		// cursor copied by the caller could rewind a concurrent actor commit.
		var revision string
		err := tx.QueryRowContext(ctx, `SELECT revision,event_cursor FROM engine_snapshots WHERE subject_id=? AND session_id=?`, subject, id).Scan(&revision, &b.EventCursor)
		if errors.Is(err, sql.ErrNoRows) {
			b.EventCursor = "0"
		} else if err != nil {
			return err
		} else if current, err := strconv.ParseUint(revision, 10, 64); err != nil || current > b.Snapshot.Revision {
			return engine.ErrConflict
		}
	}
	for _, i := range b.Items {
		if !typedobservation.Cursor(i.Cursor).Valid() || !utf8.ValidString(i.Text) || len(i.Text) > provider.MaximumInline || i.At.IsZero() || (i.Kind != "user" && i.Kind != "assistant") {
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
	if err = recordPush(ctx, tx, subject, id, b.BindingID, b.Snapshot.Head, b.PushTimelineBaseline, b.PushSignals); err != nil {
		return err
	}
	if b.HistoryOnly {
		if _, err = tx.ExecContext(ctx, `UPDATE engine_snapshots SET timeline_cursor=? WHERE subject_id=? AND session_id=?`, b.TimelineCursor, subject, id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO session_foundation(subject_id,session_id,history_status,timeline_head) VALUES (?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET history_status=CASE WHEN excluded.history_status='ready' AND EXISTS(SELECT 1 FROM engine_snapshots e WHERE e.subject_id=? AND e.session_id=? AND e.closed_at IS NOT NULL) THEN 'pending' ELSE excluded.history_status END,timeline_head=excluded.timeline_head`, subject, id, b.HistoryStatus, b.TimelineHead, subject, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "COMMIT")
		if err == nil {
			r.store.nativeM2D4ObserveCommit(subject, id, b)
		}
		return err
	}
	if b.Snapshot.CloseProgressSignature != "" {
		if len(b.Snapshot.CloseProgressSignature) > 4096 {
			return engine.ErrInvalid
		}
		var signature, progressRaw string
		err := tx.QueryRowContext(ctx, "SELECT signature,progress_at FROM v2_close_observations WHERE subject_id=? AND session_id=?", subject, id).Scan(&signature, &progressRaw)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		progressAt := b.Snapshot.At
		if err == nil && signature == b.Snapshot.CloseProgressSignature {
			progressAt, err = time.Parse(time.RFC3339Nano, progressRaw)
			if err != nil {
				return err
			}
		}
		attention := b.Snapshot.Closing && b.Snapshot.At.Sub(progressAt) >= 10*time.Minute
		if _, err = tx.ExecContext(ctx, `INSERT INTO v2_close_observations VALUES(?,?,?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET signature=excluded.signature,progress_at=excluded.progress_at,closing=excluded.closing,attention=excluded.attention`, subject, id, b.Snapshot.CloseProgressSignature, timestamp(progressAt), b.Snapshot.Closing, attention); err != nil {
			return err
		}
	}
	var closed any
	if b.Snapshot.Closed {
		closed = timestamp(b.Snapshot.At)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO engine_snapshots VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET lifecycle=excluded.lifecycle,health=excluded.health,revision=excluded.revision,event_cursor=excluded.event_cursor,pending_approvals=excluded.pending_approvals,active=excluded.active,closed_at=COALESCE(engine_snapshots.closed_at,excluded.closed_at),observed_at=excluded.observed_at`, subject, id, b.Snapshot.Lifecycle, b.Health, strconv.FormatUint(b.Snapshot.Revision, 10), b.TimelineCursor, b.EventCursor, b.Snapshot.Pending, b.Snapshot.Active, closed, timestamp(b.Snapshot.At)); err != nil {
		return err
	}
	// Creation mode can be installed only by RecordCreationMode with trusted
	// immutable provenance. Snapshot refreshes update observed access only.
	if _, err = tx.ExecContext(ctx, `INSERT INTO session_foundation(subject_id,session_id,requested_access,effective_access,attention,history_status,timeline_head) VALUES (?,?,?,?,?,COALESCE(NULLIF(?,''),'pending'),?)
 ON CONFLICT(subject_id,session_id) DO UPDATE SET requested_access=excluded.requested_access,effective_access=excluded.effective_access,attention=excluded.attention,history_status=CASE WHEN ?='' THEN session_foundation.history_status ELSE excluded.history_status END,timeline_head=CASE WHEN ?='' THEN session_foundation.timeline_head ELSE excluded.timeline_head END`, subject, id, b.Snapshot.RequestedAccess, b.Snapshot.EffectiveAccess, b.Snapshot.Attention, b.HistoryStatus, b.TimelineHead, b.HistoryStatus, b.TimelineHead); err != nil {
		return err
	}
	// Keep the most recent 30 turns' activity; conversation retention is separate.
	if _, err = tx.ExecContext(ctx, `DELETE FROM activity_events WHERE subject_id=? AND session_id=? AND turn_id NOT IN (SELECT turn_id FROM activity_events WHERE subject_id=? AND session_id=? GROUP BY turn_id ORDER BY MAX(occurred_at) DESC LIMIT 30)`, subject, id, subject, id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "COMMIT")
	if err == nil {
		r.store.nativeM2D4ObserveCommit(subject, id, b)
	}
	return err
}
func (r EngineRepository) Conversation(ctx context.Context, subject, id, before, after string, limit int) (engine.Page, error) {
	if limit < 1 || limit > 100 || before != "" && !typedobservation.Cursor(before).Valid() || after != "" && !typedobservation.Cursor(after).Valid() || before != "" && after != "" {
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
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cutoff := timestamp(now.Add(-retention))
	// Keep only the latest user activity timestamp for each still-attached workspace.
	if _, err = tx.ExecContext(ctx, `INSERT INTO pruned_workspace_usage(subject_id, workspace_id, used_at)
SELECT c.subject_id, p.workspace_id, MAX(c.occurred_at)
FROM conversation_items c
JOIN engine_snapshots e ON e.subject_id=c.subject_id AND e.session_id=c.session_id
JOIN direct_session_presentations p ON p.subject_id=c.subject_id AND p.session_id=c.session_id
JOIN workspace_attachments w ON w.subject_id=p.subject_id AND w.workspace_id=p.workspace_id
WHERE e.closed_at IS NOT NULL AND e.closed_at<? AND c.kind='user'
GROUP BY c.subject_id, p.workspace_id
ON CONFLICT(subject_id, workspace_id) DO UPDATE SET used_at=MAX(used_at, excluded.used_at)`, cutoff); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM conversation_items WHERE EXISTS (SELECT 1 FROM engine_snapshots e WHERE e.subject_id=conversation_items.subject_id AND e.session_id=conversation_items.session_id AND e.closed_at IS NOT NULL AND e.closed_at<?)`, cutoff); err != nil {
		return err
	}
	return tx.Commit()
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

// RecordCreationMode accepts only the immutable choice at the trusted creation
// boundary. Observations cannot change it, including on repeated calls.
func (r EngineRepository) RecordCreationMode(ctx context.Context, subject, id, mode string) error {
	if mode != "read_only" && mode != "can_edit" {
		return engine.ErrInvalid
	}
	result, err := r.store.writer.ExecContext(ctx, `INSERT INTO session_foundation(subject_id,session_id,creation_mode) VALUES (?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET creation_mode=excluded.creation_mode WHERE session_foundation.creation_mode IN ('unknown',excluded.creation_mode)`, subject, id, mode)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return engine.ErrInvalid
	}
	return err
}

// Activity returns only the previously validated, bounded safe projection.
func (r EngineRepository) Activity(ctx context.Context, subject, id string) ([]provider.Activity, error) {
	if _, err := r.Binding(ctx, subject, id); err != nil {
		return nil, engine.ErrNotFound
	}
	rows, err := r.store.reader.QueryContext(ctx, `SELECT data_json FROM activity_events WHERE subject_id=? AND session_id=? ORDER BY length(cursor) DESC,cursor DESC LIMIT 100`, subject, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []provider.Activity{}
	for rows.Next() {
		var data string
		var a provider.Activity
		if err = rows.Scan(&data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(data), &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func parseDraftRevision(updatedAt string) uint64 {
	if idx := strings.IndexByte(updatedAt, '|'); idx > 0 {
		if rev, err := strconv.ParseUint(updatedAt[:idx], 10, 64); err == nil {
			return rev
		}
	}
	if updatedAt != "" {
		return 1
	}
	return 0
}

func (r EngineRepository) GetDraft(ctx context.Context, subject, id string) (engine.Draft, error) {
	tx, err := r.store.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return engine.Draft{}, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM primary_session_bindings WHERE subject_id=? AND session_id=?`, subject, id).Scan(&exists); err != nil {
		return engine.Draft{}, err
	}
	if exists != 1 {
		return engine.Draft{}, engine.ErrNotFound
	}
	content, currentRev, _, err := readDraftStateTx(ctx, tx, subject, id)
	if err != nil {
		return engine.Draft{}, err
	}
	atts, err := readDraftAttachmentsTx(ctx, tx, subject, id)
	if err != nil {
		return engine.Draft{}, err
	}
	return engine.Draft{Content: content, Revision: currentRev, Attachments: atts}, nil
}

func (r EngineRepository) SaveDraft(ctx context.Context, subject, id string, expected uint64, content string) (engine.Draft, error) {
	d, _, err := r.SaveDraftWithAttachments(ctx, subject, id, expected, content, nil, content == "")
	return d, err
}

func (r EngineRepository) SaveDraftWithAttachments(ctx context.Context, subject, id string, expected uint64, content string, attachmentIDs []string, replaceAttachments bool) (engine.Draft, []string, error) {
	return r.mutateDraft(ctx, subject, id, expected, content, attachmentIDs, replaceAttachments, nil, "")
}

func (r EngineRepository) StageDraftAttachment(ctx context.Context, subject, id string, expected uint64, a engine.Attachment) (engine.Draft, []string, error) {
	if !validStagedAttachment(a) {
		return engine.Draft{}, nil, engine.ErrInvalid
	}
	return r.mutateDraft(ctx, subject, id, expected, "", nil, true, &a, "")
}

func (r EngineRepository) DiscardDraftAttachment(ctx context.Context, subject, id string, expected uint64, attachmentID string) (engine.Draft, []string, error) {
	if attachmentID == "" || len(attachmentID) > 256 {
		return engine.Draft{}, nil, engine.ErrInvalid
	}
	return r.mutateDraft(ctx, subject, id, expected, "", nil, true, nil, attachmentID)
}

func (r EngineRepository) mutateDraft(ctx context.Context, subject, id string, expected uint64, content string, attachmentIDs []string, replaceAttachments bool, staged *engine.Attachment, discard string) (engine.Draft, []string, error) {
	if !utf8.ValidString(content) || len(content) > provider.MaximumInline || len(attachmentIDs) > 8 || expected > uint64(math.MaxInt64) {
		return engine.Draft{}, nil, engine.ErrInvalid
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.Draft{}, nil, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.Draft{}, nil, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM primary_session_bindings WHERE subject_id=? AND session_id=?`, subject, id).Scan(&exists); err != nil {
		return engine.Draft{}, nil, err
	}
	if exists != 1 {
		return engine.Draft{}, nil, engine.ErrNotFound
	}
	currentContent, currentRev, highWater, err := readDraftStateTx(ctx, tx, subject, id)
	if err != nil {
		return engine.Draft{}, nil, err
	}
	currentAtts, err := readDraftAttachmentsTx(ctx, tx, subject, id)
	if err != nil {
		return engine.Draft{}, nil, err
	}
	if currentRev != expected {
		return engine.Draft{Content: currentContent, Revision: currentRev, Conflict: true, Attachments: currentAtts}, nil, nil
	}
	if staged != nil || discard != "" {
		content = currentContent
		for _, a := range currentAtts {
			if a.ID != discard {
				attachmentIDs = append(attachmentIDs, a.ID)
			}
		}
		if discard != "" && len(attachmentIDs) == len(currentAtts) {
			return engine.Draft{}, nil, engine.ErrNotFound
		}
		if staged != nil {
			if len(attachmentIDs) >= 8 {
				return engine.Draft{}, nil, engine.ErrInvalid
			}
			if err := insertAttachmentTx(ctx, tx, subject, id, *staged); err != nil {
				return engine.Draft{}, nil, err
			}
			attachmentIDs = append(attachmentIDs, staged.ID)
		}
	}
	if max(currentRev, highWater) >= uint64(math.MaxInt64) {
		return engine.Draft{}, nil, engine.ErrInvalid
	}
	nextRev := max(currentRev, highWater) + 1
	now := timestamp(time.Now().UTC())
	stamped := strconv.FormatUint(nextRev, 10) + "|" + now
	if _, err = tx.ExecContext(ctx, `INSERT INTO drafts(subject_id,session_id,content,updated_at) VALUES (?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET content=excluded.content,updated_at=excluded.updated_at`, subject, id, content, stamped); err != nil {
		return engine.Draft{}, nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO draft_revisions(subject_id,session_id,current_revision,high_water_revision,updated_at) VALUES (?,?,?,?,?) ON CONFLICT(subject_id,session_id) DO UPDATE SET current_revision=excluded.current_revision,high_water_revision=excluded.high_water_revision,updated_at=excluded.updated_at`, subject, id, nextRev, nextRev, now); err != nil {
		return engine.Draft{}, nil, err
	}
	finalAtts := currentAtts
	var tombstoned []string
	if replaceAttachments {
		if err = replaceDraftAttachmentsTx(ctx, tx, subject, id, attachmentIDs); err != nil {
			return engine.Draft{}, nil, err
		}
		finalAtts, err = readDraftAttachmentsTx(ctx, tx, subject, id)
		if err != nil {
			return engine.Draft{}, nil, err
		}
		tombstoned, err = sweepUnreferencedAttachmentsTx(ctx, tx, subject, id)
		if err != nil {
			return engine.Draft{}, nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.Draft{}, nil, err
	}
	return engine.Draft{Content: content, Revision: nextRev, Conflict: false, Attachments: finalAtts}, tombstoned, nil
}

func (r EngineRepository) UpdateSession(ctx context.Context, subject, id string, patch engine.SessionPatch) (engine.Summary, error) {
	if patch.Name == nil && patch.Favorite == nil && patch.Archived == nil {
		return engine.Summary{}, engine.ErrInvalid
	}
	var cleanedName string
	if patch.Name != nil {
		if !workspace.ValidName(*patch.Name) {
			return engine.Summary{}, engine.ErrInvalid
		}
		cleanedName = *patch.Name
	}
	tx, err := r.store.writer.Conn(ctx)
	if err != nil {
		return engine.Summary{}, err
	}
	defer tx.Close()
	if _, err = tx.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return engine.Summary{}, err
	}
	defer tx.ExecContext(context.Background(), "ROLLBACK")
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM primary_session_bindings WHERE subject_id=? AND session_id=?`, subject, id).Scan(&exists); err != nil {
		return engine.Summary{}, err
	}
	if exists != 1 {
		return engine.Summary{}, engine.ErrNotFound
	}
	if patch.Name != nil {
		if _, err = tx.ExecContext(ctx, `UPDATE direct_session_presentations SET display_name=? WHERE subject_id=? AND session_id=?`, cleanedName, subject, id); err != nil {
			return engine.Summary{}, err
		}
	}
	if patch.Archived != nil {
		hidden := 0
		if *patch.Archived {
			hidden = 1
		}
		if _, err = tx.ExecContext(ctx, `UPDATE direct_session_presentations SET hidden=? WHERE subject_id=? AND session_id=?`, hidden, subject, id); err != nil {
			return engine.Summary{}, err
		}
		if *patch.Archived {
			if _, err = tx.ExecContext(ctx, `UPDATE navigation_state SET session_id=NULL WHERE subject_id=? AND session_id=?`, subject, id); err != nil {
				return engine.Summary{}, err
			}
		}
	}
	if patch.Favorite != nil {
		if *patch.Favorite {
			if _, err = tx.ExecContext(ctx, `INSERT INTO direct_session_favorites(subject_id,session_id) VALUES (?,?) ON CONFLICT(subject_id,session_id) DO NOTHING`, subject, id); err != nil {
				return engine.Summary{}, err
			}
		} else {
			if _, err = tx.ExecContext(ctx, `DELETE FROM direct_session_favorites WHERE subject_id=? AND session_id=?`, subject, id); err != nil {
				return engine.Summary{}, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "COMMIT"); err != nil {
		return engine.Summary{}, err
	}
	return r.Get(ctx, subject, id)
}
