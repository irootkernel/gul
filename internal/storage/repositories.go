package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	engine "github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/workspace"
)

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

type AuthRepository struct{ store *Store }
type PresentationRepository struct{ store *Store }
type AttemptRepository struct{ store *Store }

func (s *Store) Auth() AuthRepository                 { return AuthRepository{s} }
func (s *Store) Presentation() PresentationRepository { return PresentationRepository{s} }
func (s *Store) Attempts() AttemptRepository          { return AttemptRepository{s} }

// CreateAccount retains the foundation subject-seeding port, without allowing
// a second subject. Password provisioning uses InitializePasswordAccount.
func (r AuthRepository) CreateAccount(ctx context.Context, subjectID string, createdAt time.Time) error {
	if subjectID == "" || createdAt.IsZero() {
		return errors.New("invalid account")
	}
	result, err := r.store.writer.ExecContext(ctx, "INSERT INTO app_account(subject_id, created_at) SELECT ?, ? WHERE NOT EXISTS (SELECT 1 FROM app_account)", subjectID, timestamp(createdAt))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return auth.ErrAlreadyConfigured
	}
	return err
}

// Only a digest of the bearer token is retained; token creation belongs to E8.
func (r AuthRepository) IssueSession(ctx context.Context, tokenSHA256, subjectID string, expiresAt time.Time) error {
	if !sha256Hex.MatchString(tokenSHA256) || subjectID == "" || expiresAt.IsZero() {
		return errors.New("invalid web session")
	}
	_, err := r.store.writer.ExecContext(ctx, "INSERT INTO web_sessions(token_sha256, subject_id, expires_at) VALUES (?, ?, ?)", tokenSHA256, subjectID, timestamp(expiresAt))
	return err
}

func (r AuthRepository) SessionSubject(ctx context.Context, tokenSHA256 string, now time.Time) (string, error) {
	if !sha256Hex.MatchString(tokenSHA256) || now.IsZero() {
		return "", errors.New("invalid web session lookup")
	}
	var subjectID string
	err := r.store.reader.QueryRowContext(ctx, "SELECT subject_id FROM web_sessions WHERE token_sha256 = ? AND expires_at > ? AND revoked_at IS NULL", tokenSHA256, timestamp(now)).Scan(&subjectID)
	return subjectID, err
}

func (r AuthRepository) RevokeSession(ctx context.Context, tokenSHA256 string, at time.Time) error {
	if !sha256Hex.MatchString(tokenSHA256) || at.IsZero() {
		return errors.New("invalid web session revocation")
	}
	result, err := r.store.writer.ExecContext(ctx, "UPDATE web_sessions SET revoked_at = ? WHERE token_sha256 = ? AND revoked_at IS NULL", timestamp(at), tokenSHA256)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.Join(sql.ErrNoRows, auth.ErrInvalidSession)
	}
	return nil
}

type WorkspaceEntry = workspace.Metadata

type DirectSessionPresentation = engine.DirectSessionMetadata

func (r PresentationRepository) Workspace(ctx context.Context, subjectID, workspaceID string) (WorkspaceEntry, error) {
	var entry WorkspaceEntry
	err := r.store.reader.QueryRowContext(ctx, `SELECT e.display_name, e.hidden, f.workspace_id IS NOT NULL
FROM workspace_entries AS e JOIN workspace_attachments AS a USING(subject_id, workspace_id)
LEFT JOIN workspace_favorites AS f USING(subject_id, workspace_id)
WHERE e.subject_id = ? AND e.workspace_id = ?`, subjectID, workspaceID).
		Scan(&entry.DisplayName, &entry.Hidden, &entry.Favorite)
	entry.SubjectID, entry.WorkspaceID = subjectID, workspaceID
	if errors.Is(err, sql.ErrNoRows) {
		return WorkspaceEntry{}, workspace.ErrMetadataNotFound
	}
	return entry, err
}

// InsertDirectSessionIfAbsent preserves Gul-local metadata on rediscovery.
func (r PresentationRepository) InsertDirectSessionIfAbsent(ctx context.Context, entry DirectSessionPresentation) error {
	if entry.SubjectID == "" || entry.SessionID == "" || entry.WorkspaceID == "" || !workspace.ValidName(entry.DisplayName) {
		return workspace.ErrMetadataInvalid
	}
	_, err := r.store.writer.ExecContext(ctx, `INSERT INTO direct_session_presentations(subject_id, session_id, workspace_id, display_name, hidden)
VALUES (?, ?, ?, ?, ?) ON CONFLICT(subject_id, session_id) DO NOTHING`,
		entry.SubjectID, entry.SessionID, entry.WorkspaceID, entry.DisplayName, entry.Archived)
	return err
}

func (r PresentationRepository) DirectSession(ctx context.Context, subjectID, sessionID string) (DirectSessionPresentation, error) {
	entry := DirectSessionPresentation{SubjectID: subjectID, SessionID: sessionID}
	err := r.store.reader.QueryRowContext(ctx, `SELECT d.workspace_id, d.display_name, d.hidden, f.session_id IS NOT NULL
FROM direct_session_presentations AS d LEFT JOIN direct_session_favorites AS f USING(subject_id, session_id)
WHERE d.subject_id = ? AND d.session_id = ?`, subjectID, sessionID).
		Scan(&entry.WorkspaceID, &entry.DisplayName, &entry.Archived, &entry.Favorite)
	if errors.Is(err, sql.ErrNoRows) {
		return DirectSessionPresentation{}, workspace.ErrMetadataNotFound
	}
	return entry, err
}

type BindingReference struct {
	BindingID            string
	SubjectID            string
	CredentialKey        string
	ExpectedControllerID string
	Health               string
}

func validLogicalKey(key string) bool {
	return fs.ValidPath(key) && path.Clean(key) == key && key != "." && !strings.ContainsRune(key, '\\')
}

func (r PresentationRepository) PutBinding(ctx context.Context, binding BindingReference) error {
	if binding.BindingID == "" || binding.SubjectID == "" || !validLogicalKey(binding.CredentialKey) ||
		binding.ExpectedControllerID == "" || (binding.Health != "unknown" && binding.Health != "healthy" && binding.Health != "blocked") {
		return errors.New("invalid controller binding reference")
	}
	result, err := r.store.writer.ExecContext(ctx, `INSERT INTO controller_binding_references(binding_id, subject_id, credential_key, expected_controller_id, health)
VALUES (?, ?, ?, ?, ?) ON CONFLICT(binding_id) DO UPDATE SET credential_key = excluded.credential_key, expected_controller_id = excluded.expected_controller_id, health = excluded.health WHERE subject_id = excluded.subject_id AND (NOT EXISTS(SELECT 1 FROM controller_credential_metadata m WHERE m.binding_id=excluded.binding_id) OR (credential_key=excluded.credential_key AND expected_controller_id=excluded.expected_controller_id))`,
		binding.BindingID, binding.SubjectID, binding.CredentialKey, binding.ExpectedControllerID, binding.Health)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return sql.ErrNoRows
	}
	return nil
}

type OperationAttempt = engine.OperationAttempt
type ControllerReference = engine.ControllerReference

func validateAttempt(attempt OperationAttempt) error {
	if attempt.OperationID == "" || attempt.SubjectID == "" || attempt.Kind == "" ||
		(attempt.Kind != "StartRun" && attempt.Kind != "SubmitTurn" && attempt.Kind != "InterruptTurn" && attempt.Kind != "ResolveInteraction" && attempt.Kind != "CloseRun" && attempt.Kind != "RecoverRun" && attempt.Kind != "ReconcileRun" && attempt.Kind != "AcquireWriter" && attempt.Kind != "ReleaseWriter") ||
		!sha256Hex.MatchString(attempt.RequestSHA256) || attempt.CreatedAt.IsZero() ||
		attempt.State != "pending" ||
		(attempt.ReplayKey != "" && (attempt.Kind != "StartRun" || !validLogicalKey(attempt.ReplayKey))) ||
		(attempt.ReplayAvailable != (attempt.ReplayKey != "")) ||
		(attempt.ReplayAvailable && len(attempt.ControllerReferences) == 0) {
		return errors.New("invalid provider operation attempt")
	}
	seen := make(map[string]bool, len(attempt.ControllerReferences))
	for _, reference := range attempt.ControllerReferences {
		if (reference.Role != "source" && reference.Role != "destination") || seen[reference.Role] ||
			reference.ExpectedControllerID == "" || (reference.CredentialKey == "") == (reference.BindingID == "") ||
			(reference.CredentialKey != "" && !validLogicalKey(reference.CredentialKey)) ||
			(reference.BindingID != "" && !validLogicalKey(reference.BindingID)) {
			return errors.New("invalid Controller reference")
		}
		seen[reference.Role] = true
	}
	return nil
}

func (r AttemptRepository) Record(ctx context.Context, attempt OperationAttempt) error {
	if err := validateAttempt(attempt); err != nil {
		return err
	}
	references, err := json.Marshal(attempt.ControllerReferences)
	if err != nil {
		return err
	}
	_, err = r.store.writer.ExecContext(ctx, `INSERT INTO provider_operation_attempts
(operation_id, subject_id, operation_kind, request_sha256, replay_key, replay_available, controller_references, state, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, attempt.OperationID, attempt.SubjectID, attempt.Kind, attempt.RequestSHA256,
		nullIfEmpty(attempt.ReplayKey), attempt.ReplayAvailable, string(references), attempt.State, timestamp(attempt.CreatedAt))
	return err
}

func (r AttemptRepository) Get(ctx context.Context, operationID string) (OperationAttempt, error) {
	var attempt OperationAttempt
	var replayKey sql.NullString
	var references string
	var createdAt string
	err := r.store.reader.QueryRowContext(ctx, `SELECT subject_id, operation_kind, request_sha256, replay_key, replay_available, controller_references, state, created_at
FROM provider_operation_attempts WHERE operation_id = ?`, operationID).
		Scan(&attempt.SubjectID, &attempt.Kind, &attempt.RequestSHA256, &replayKey, &attempt.ReplayAvailable, &references, &attempt.State, &createdAt)
	if err != nil {
		return OperationAttempt{}, err
	}
	attempt.OperationID = operationID
	attempt.ReplayKey = replayKey.String
	if err := json.Unmarshal([]byte(references), &attempt.ControllerReferences); err != nil {
		return OperationAttempt{}, err
	}
	attempt.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	return attempt, err
}

func (r AttemptRepository) MarkOutcomeUnknown(ctx context.Context, operationID string) error {
	result, err := r.store.writer.ExecContext(ctx, "UPDATE provider_operation_attempts SET state = 'outcome_unknown' WHERE operation_id = ? AND state = 'pending'", operationID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return sql.ErrNoRows
	}
	return nil
}

// ExpireReplay removes replay availability without resolving an unknown outcome.
// The coordinator removes the external replay file before clearing this reference.
func (r AttemptRepository) ExpireReplay(ctx context.Context, operationID string) error {
	if operationID == "" {
		return errors.New("invalid operation ID")
	}
	result, err := r.store.writer.ExecContext(ctx, "UPDATE provider_operation_attempts SET replay_key = NULL, replay_available = 0 WHERE operation_id = ? AND replay_available = 1 AND state IN ('pending', 'outcome_unknown')", operationID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return sql.ErrNoRows
	}
	return nil
}

// MarkResolved clears the logical replay reference. The coordinator must remove
// its external replay file before calling this method.
func (r AttemptRepository) MarkResolved(ctx context.Context, operationID string) error {
	if operationID == "" {
		return errors.New("invalid operation ID")
	}
	result, err := r.store.writer.ExecContext(ctx, "UPDATE provider_operation_attempts SET state = 'resolved', replay_key = NULL, replay_available = 0 WHERE operation_id = ? AND state IN ('pending', 'outcome_unknown')", operationID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return sql.ErrNoRows
	}
	return nil
}

// Fixed-width UTC timestamps retain chronological ordering in SQLite TEXT comparisons.
func timestamp(at time.Time) string { return at.UTC().Format("2006-01-02T15:04:05.000000000Z") }

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}
