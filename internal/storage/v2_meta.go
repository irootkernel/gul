package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/workspace"
)

var dolgoraeV2Statements = []string{
	`CREATE TABLE dolgoraev2_session_meta (
subject_id TEXT NOT NULL REFERENCES app_account(subject_id) ON DELETE CASCADE,
session_id TEXT NOT NULL,
workspace_id TEXT NOT NULL,
display_name TEXT NOT NULL,
favorite INTEGER NOT NULL DEFAULT 0 CHECK(favorite IN (0,1)),
archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0,1)),
unread INTEGER NOT NULL DEFAULT 0 CHECK(unread IN (0,1)),
updated_at TEXT NOT NULL,
PRIMARY KEY(subject_id, session_id)
)`,
	`CREATE TABLE dolgoraev2_drafts (
subject_id TEXT NOT NULL REFERENCES app_account(subject_id) ON DELETE CASCADE,
session_id TEXT NOT NULL,
content TEXT NOT NULL DEFAULT '',
revision INTEGER NOT NULL DEFAULT 0,
updated_at TEXT NOT NULL,
PRIMARY KEY(subject_id, session_id)
)`,
	`CREATE TABLE dolgoraev2_attachments (
attachment_id TEXT PRIMARY KEY,
subject_id TEXT NOT NULL REFERENCES app_account(subject_id) ON DELETE CASCADE,
session_id TEXT NOT NULL,
media_type TEXT NOT NULL,
byte_length INTEGER NOT NULL,
sha256 TEXT NOT NULL,
detail TEXT NOT NULL DEFAULT '',
local_path TEXT NOT NULL DEFAULT '',
created_at TEXT NOT NULL
)`,
	`CREATE INDEX dolgoraev2_attachments_session ON dolgoraev2_attachments(subject_id, session_id)`,
}

// V2MetaRepository implements engine.MetaStore over SQLite.
type V2MetaRepository struct{ store *Store }

func (s *Store) V2Meta() V2MetaRepository { return V2MetaRepository{s} }

var _ engine.MetaStore = V2MetaRepository{}

func (r V2MetaRepository) ListSessionMeta(ctx context.Context, subjectID string) ([]engine.DirectSessionMetadata, error) {
	rows, err := r.store.reader.QueryContext(ctx, `SELECT session_id, workspace_id, display_name, favorite, archived, unread, updated_at
FROM dolgoraev2_session_meta WHERE subject_id = ?`, subjectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.DirectSessionMetadata
	for rows.Next() {
		var m engine.DirectSessionMetadata
		var fav, arch, unread int
		var updated string
		if err := rows.Scan(&m.SessionID, &m.WorkspaceID, &m.DisplayName, &fav, &arch, &unread, &updated); err != nil {
			return nil, err
		}
		m.SubjectID = subjectID
		m.Favorite = fav != 0
		m.Archived = arch != 0
		m.Unread = unread != 0
		m.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r V2MetaRepository) GetSessionMeta(ctx context.Context, subjectID, sessionID string) (engine.DirectSessionMetadata, error) {
	var m engine.DirectSessionMetadata
	var fav, arch, unread int
	var updated string
	err := r.store.reader.QueryRowContext(ctx, `SELECT workspace_id, display_name, favorite, archived, unread, updated_at
FROM dolgoraev2_session_meta WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID).
		Scan(&m.WorkspaceID, &m.DisplayName, &fav, &arch, &unread, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return m, engine.ErrNotFound
	}
	if err != nil {
		return m, err
	}
	m.SubjectID, m.SessionID = subjectID, sessionID
	m.Favorite = fav != 0
	m.Archived = arch != 0
	m.Unread = unread != 0
	m.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return m, nil
}

func (r V2MetaRepository) UpsertSessionMeta(ctx context.Context, m engine.DirectSessionMetadata) error {
	now := m.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, err := r.store.writer.ExecContext(ctx, `INSERT INTO dolgoraev2_session_meta(subject_id, session_id, workspace_id, display_name, favorite, archived, unread, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(subject_id, session_id) DO UPDATE SET
  workspace_id = excluded.workspace_id,
  display_name = excluded.display_name,
  favorite = excluded.favorite,
  archived = excluded.archived,
  unread = excluded.unread,
  updated_at = excluded.updated_at`,
		m.SubjectID, m.SessionID, m.WorkspaceID, m.DisplayName, boolInt(m.Favorite), boolInt(m.Archived), boolInt(m.Unread), timestamp(now))
	return err
}

func (r V2MetaRepository) UpdateSessionFlags(ctx context.Context, subjectID, sessionID string, name *string, favorite, archived *bool) (engine.DirectSessionMetadata, error) {
	cur, err := r.GetSessionMeta(ctx, subjectID, sessionID)
	if err != nil {
		return cur, err
	}
	if name != nil {
		cur.DisplayName = *name
	}
	if favorite != nil {
		cur.Favorite = *favorite
	}
	if archived != nil {
		cur.Archived = *archived
	}
	cur.UpdatedAt = time.Now().UTC()
	if err := r.UpsertSessionMeta(ctx, cur); err != nil {
		return cur, err
	}
	return cur, nil
}

func (r V2MetaRepository) listAttachmentsTx(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, subjectID, sessionID string) ([]engine.Attachment, error) {
	rows, err := q.QueryContext(ctx, `SELECT attachment_id, media_type, byte_length, sha256, detail, local_path
FROM dolgoraev2_attachments WHERE subject_id = ? AND session_id = ? ORDER BY created_at, attachment_id`, subjectID, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.Attachment
	for rows.Next() {
		var a engine.Attachment
		if err := rows.Scan(&a.ID, &a.MediaType, &a.ByteLength, &a.SHA256, &a.Detail, &a.LocalPath); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r V2MetaRepository) GetDraft(ctx context.Context, subjectID, sessionID string) (engine.Draft, error) {
	var d engine.Draft
	err := r.store.reader.QueryRowContext(ctx, `SELECT content, revision FROM dolgoraev2_drafts WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID).
		Scan(&d.Content, &d.Revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return d, err
	}
	atts, err := r.listAttachmentsTx(ctx, r.store.reader, subjectID, sessionID)
	if err != nil {
		return d, err
	}
	d.Attachments = atts
	return d, nil
}

func (r V2MetaRepository) SaveDraft(ctx context.Context, subjectID, sessionID string, expectedRev uint64, content string, attachmentIDs []string, replaceAttachments bool) (engine.Draft, bool, []string, error) {
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return engine.Draft{}, false, nil, err
	}
	defer tx.Rollback()

	var curContent string
	var curRev uint64
	err = tx.QueryRowContext(ctx, `SELECT content, revision FROM dolgoraev2_drafts WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID).
		Scan(&curContent, &curRev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return engine.Draft{}, false, nil, err
	}
	if curRev != expectedRev {
		atts, _ := r.listAttachmentsTx(ctx, tx, subjectID, sessionID)
		return engine.Draft{Content: curContent, Revision: curRev, Attachments: atts}, true, nil, nil
	}

	nextRev := curRev + 1
	_, err = tx.ExecContext(ctx, `INSERT INTO dolgoraev2_drafts(subject_id, session_id, content, revision, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(subject_id, session_id) DO UPDATE SET content = excluded.content, revision = excluded.revision, updated_at = excluded.updated_at`,
		subjectID, sessionID, content, nextRev, timestamp(time.Now()))
	if err != nil {
		return engine.Draft{}, false, nil, err
	}

	var removedPaths []string
	if replaceAttachments {
		keep := make(map[string]bool, len(attachmentIDs))
		for _, id := range attachmentIDs {
			keep[id] = true
		}
		existing, err := r.listAttachmentsTx(ctx, tx, subjectID, sessionID)
		if err != nil {
			return engine.Draft{}, false, nil, err
		}
		for _, a := range existing {
			if !keep[a.ID] {
				if _, err := tx.ExecContext(ctx, `DELETE FROM dolgoraev2_attachments WHERE attachment_id = ? AND subject_id = ?`, a.ID, subjectID); err != nil {
					return engine.Draft{}, false, nil, err
				}
				if a.LocalPath != "" {
					removedPaths = append(removedPaths, a.LocalPath)
				}
			}
		}
	}
	atts, err := r.listAttachmentsTx(ctx, tx, subjectID, sessionID)
	if err != nil {
		return engine.Draft{}, false, nil, err
	}
	if err := tx.Commit(); err != nil {
		return engine.Draft{}, false, nil, err
	}
	return engine.Draft{Content: content, Revision: nextRev, Attachments: atts}, false, removedPaths, nil
}

func (r V2MetaRepository) ConsumeDraft(ctx context.Context, subjectID, sessionID string, expectedRev uint64) (engine.Draft, []string, error) {
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return engine.Draft{}, nil, err
	}
	defer tx.Rollback()

	var curRev uint64
	err = tx.QueryRowContext(ctx, `SELECT revision FROM dolgoraev2_drafts WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID).Scan(&curRev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return engine.Draft{}, nil, err
	}
	if curRev != expectedRev {
		return engine.Draft{}, nil, engine.ErrConflict
	}
	existing, err := r.listAttachmentsTx(ctx, tx, subjectID, sessionID)
	if err != nil {
		return engine.Draft{}, nil, err
	}
	var removedPaths []string
	for _, a := range existing {
		if a.LocalPath != "" {
			removedPaths = append(removedPaths, a.LocalPath)
		}
	}
	nextRev := curRev + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO dolgoraev2_drafts(subject_id, session_id, content, revision, updated_at)
VALUES (?, ?, '', ?, ?)
ON CONFLICT(subject_id, session_id) DO UPDATE SET content = '', revision = excluded.revision, updated_at = excluded.updated_at`,
		subjectID, sessionID, nextRev, timestamp(time.Now())); err != nil {
		return engine.Draft{}, nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM dolgoraev2_attachments WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID); err != nil {
		return engine.Draft{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return engine.Draft{}, nil, err
	}
	return engine.Draft{Content: "", Revision: nextRev}, removedPaths, nil
}

func (r V2MetaRepository) StageAttachment(ctx context.Context, subjectID, sessionID string, expectedRev uint64, att engine.Attachment) (engine.Draft, error) {
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return engine.Draft{}, err
	}
	defer tx.Rollback()

	var curContent string
	var curRev uint64
	err = tx.QueryRowContext(ctx, `SELECT content, revision FROM dolgoraev2_drafts WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID).
		Scan(&curContent, &curRev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return engine.Draft{}, err
	}
	if curRev != expectedRev {
		return engine.Draft{}, engine.ErrConflict
	}
	nextRev := curRev + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO dolgoraev2_drafts(subject_id, session_id, content, revision, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(subject_id, session_id) DO UPDATE SET revision = excluded.revision, updated_at = excluded.updated_at`,
		subjectID, sessionID, curContent, nextRev, timestamp(time.Now())); err != nil {
		return engine.Draft{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO dolgoraev2_attachments(attachment_id, subject_id, session_id, media_type, byte_length, sha256, detail, local_path, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		att.ID, subjectID, sessionID, att.MediaType, att.ByteLength, att.SHA256, att.Detail, att.LocalPath, timestamp(time.Now())); err != nil {
		return engine.Draft{}, err
	}
	atts, err := r.listAttachmentsTx(ctx, tx, subjectID, sessionID)
	if err != nil {
		return engine.Draft{}, err
	}
	if err := tx.Commit(); err != nil {
		return engine.Draft{}, err
	}
	return engine.Draft{Content: curContent, Revision: nextRev, Attachments: atts}, nil
}

func (r V2MetaRepository) DiscardAttachment(ctx context.Context, subjectID, sessionID string, expectedRev uint64, attachmentID string) (engine.Draft, []string, error) {
	tx, err := r.store.writer.BeginTx(ctx, nil)
	if err != nil {
		return engine.Draft{}, nil, err
	}
	defer tx.Rollback()

	var curContent string
	var curRev uint64
	err = tx.QueryRowContext(ctx, `SELECT content, revision FROM dolgoraev2_drafts WHERE subject_id = ? AND session_id = ?`, subjectID, sessionID).
		Scan(&curContent, &curRev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return engine.Draft{}, nil, err
	}
	if curRev != expectedRev {
		return engine.Draft{}, nil, engine.ErrConflict
	}
	var removedPath string
	_ = tx.QueryRowContext(ctx, `SELECT local_path FROM dolgoraev2_attachments WHERE attachment_id = ? AND subject_id = ? AND session_id = ?`, attachmentID, subjectID, sessionID).Scan(&removedPath)
	nextRev := curRev + 1
	if _, err := tx.ExecContext(ctx, `DELETE FROM dolgoraev2_attachments WHERE attachment_id = ? AND subject_id = ? AND session_id = ?`, attachmentID, subjectID, sessionID); err != nil {
		return engine.Draft{}, nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO dolgoraev2_drafts(subject_id, session_id, content, revision, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(subject_id, session_id) DO UPDATE SET revision = excluded.revision, updated_at = excluded.updated_at`,
		subjectID, sessionID, curContent, nextRev, timestamp(time.Now())); err != nil {
		return engine.Draft{}, nil, err
	}
	atts, err := r.listAttachmentsTx(ctx, tx, subjectID, sessionID)
	if err != nil {
		return engine.Draft{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return engine.Draft{}, nil, err
	}
	var removed []string
	if removedPath != "" {
		removed = []string{removedPath}
	}
	return engine.Draft{Content: curContent, Revision: nextRev, Attachments: atts}, removed, nil
}

func (r V2MetaRepository) ListWorkspaces(ctx context.Context, subjectID string) ([]workspace.Attachment, error) {
	return r.store.Presentation().ListAttachments(ctx, subjectID)
}

func (r V2MetaRepository) WorkspaceByID(ctx context.Context, subjectID, workspaceID string) (workspace.Attachment, error) {
	return r.store.Presentation().Attachment(ctx, subjectID, workspaceID)
}

func (r V2MetaRepository) WorkspaceByPath(ctx context.Context, subjectID, canonicalPath string) (workspace.Attachment, error) {
	list, err := r.store.Presentation().ListAttachments(ctx, subjectID)
	if err != nil {
		return workspace.Attachment{}, err
	}
	for _, ws := range list {
		if ws.CanonicalRoot == canonicalPath {
			return ws, nil
		}
	}
	return workspace.Attachment{}, workspace.ErrAttachmentNotFound
}

func (r V2MetaRepository) TouchWorkspaceUsage(ctx context.Context, subjectID, workspaceID string) error {
	_, err := r.store.writer.ExecContext(ctx, `INSERT INTO workspace_usage(subject_id, workspace_id, last_used_at)
VALUES (?, ?, ?) ON CONFLICT(subject_id, workspace_id) DO UPDATE SET last_used_at = excluded.last_used_at`,
		subjectID, workspaceID, timestamp(time.Now()))
	return err
}

func (r V2MetaRepository) LastUsedWorkspace(ctx context.Context, subjectID string) (string, error) {
	var wsID string
	err := r.store.reader.QueryRowContext(ctx, `SELECT workspace_id FROM workspace_usage WHERE subject_id = ? ORDER BY last_used_at DESC LIMIT 1`, subjectID).Scan(&wsID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return wsID, err
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
