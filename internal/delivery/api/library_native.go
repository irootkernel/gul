package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/files"
)

type LibraryImportPicker interface {
	PickLibraryFolder(context.Context) (string, error)
}

type LibrarySavePicker interface {
	PickLibrarySave(context.Context, string) (string, error)
}

type libraryNativeRequest struct {
	Workspace   string `json:"workspace"`
	Project     string `json:"project_id"`
	Title       string `json:"title"`
	Draft       string `json:"draft_id"`
	IfMatch     string `json:"if_match"`
	DefaultPage string `json:"default_page"`
	Document    string `json:"document_id"`
	Version     string `json:"version_id"`
	Path        string `json:"path"`
	Reference   string `json:"reference"`
}

func (in libraryNativeRequest) valid(method string) bool {
	if in.Workspace != "" && !contracts.ConsoleUUID(in.Workspace) {
		return false
	}
	switch method {
	case "NativeImport":
		return contracts.ConsoleUUID(in.Project) && strings.TrimSpace(in.Title) != "" && len(in.Title) <= 256 && contracts.ConsoleText(in.Title)
	case "NativeReplaceDraft":
		if !contracts.ConsoleUUID(in.Project) || !contracts.ConsoleUUID(in.Draft) || !contracts.ConsoleETag(in.IfMatch) {
			return false
		}
		if strings.TrimSpace(in.Title) != "" && (len(in.Title) > 256 || !contracts.ConsoleText(in.Title)) {
			return false
		}
		if strings.TrimSpace(in.DefaultPage) != "" && !contracts.ConsolePage(strings.TrimSpace(in.DefaultPage)) {
			return false
		}
		return true
	case "NativeSave":
		return contracts.ConsoleUUID(in.Document) && contracts.ConsoleUUID(in.Version) && contracts.ConsolePage(in.Path)
	case "CancelNativeTransfer":
		return contracts.ConsoleUUID(in.Reference)
	}
	return false
}

const (
	libraryNativeIdle          = 45 * time.Second
	libraryNativeImportTimeout = 5 * time.Minute
)

type libraryNative struct {
	routes       *router.Router
	sessions     *auth.Sessions
	importPicker LibraryImportPicker
	savePicker   LibrarySavePicker
	private      []string
	chunkIdle    time.Duration
	mu           sync.Mutex
	active       map[string]*libraryTransfer
}

type libraryTransfer struct {
	principal, subject, workspace, origin string
	ref, cancelKey                        string
	cancel                                context.CancelFunc
	cancelled                             bool
	finalized                             bool
}

type nativeProgress struct {
	Reference string `json:"reference"`
	Phase     string `json:"phase"`
	Bytes     string `json:"accepted_bytes,omitempty"`
	Files     int    `json:"files,omitempty"`
	Job       string `json:"job_id,omitempty"`
	Code      string `json:"code,omitempty"`
}

func newLibraryNative(routes *router.Router, sessions *auth.Sessions, importer LibraryImportPicker, saver LibrarySavePicker, private []string) *libraryNative {
	return &libraryNative{routes: routes, sessions: sessions, importPicker: importer, savePicker: saver, private: private, chunkIdle: libraryNativeIdle,
		active: make(map[string]*libraryTransfer)}
}

func (n *libraryNative) serve(w http.ResponseWriter, r *http.Request, access router.Access, method string, input libraryNativeRequest) {
	parent := r.Context()
	identity, err := access.Current(parent)
	if err != nil {
		writePanelFailure(w, r, consoleFailure(401, "UNAUTHENTICATED", contracts.ActionDenied))
		return
	}
	importing := method == "NativeImport" || method == "NativeReplaceDraft"
	if access.Ingress != router.Desktop || importing && n.importPicker == nil || !importing && n.savePicker == nil {
		writePanelFailure(w, r, consoleFailure(403, "NATIVE_PICKER_UNAVAILABLE", contracts.ActionDenied))
		return
	}
	library, failure := n.routes.OpenNativeLibrary(parent, access, input.Workspace, importing)
	if failure != nil {
		writePanelFailure(w, r, failure)
		return
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	entry := &libraryTransfer{principal: identity.PrincipalRef, subject: identity.SubjectID, workspace: input.Workspace, origin: access.ShellOrigin,
		ref: uuid.NewString(), cancelKey: uuid.NewString(), cancel: cancel}
	n.mu.Lock()
	n.active[entry.ref] = entry
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		delete(n.active, entry.ref)
		n.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	controller := http.NewResponseController(w)
	encoder := json.NewEncoder(w)
	emit := func(progress nativeProgress) error {
		if err := parent.Err(); err != nil {
			return err
		}
		progress.Reference = entry.ref
		deadline := time.Now().Add(5 * time.Second)
		_ = controller.SetWriteDeadline(deadline)
		defer controller.SetWriteDeadline(time.Time{})
		if err := encoder.Encode(progress); err != nil {
			cancel()
			return err
		}
		if err := controller.Flush(); err != nil {
			cancel()
			return err
		}
		return nil
	}
	if err := emit(nativeProgress{Phase: "selecting"}); err != nil {
		return
	}
	// The transfer timer starts after the picker. Session revocation already
	// cancels the bound context while the picker is on screen.
	var idle *time.Timer
	defer func() {
		if idle != nil {
			idle.Stop()
		}
	}()
	start := func() { idle = time.AfterFunc(n.chunkIdle, cancel) }
	progress := func(p nativeProgress) error {
		idle.Reset(n.chunkIdle)
		return emit(p)
	}
	var result nativeProgress
	if importing {
		selected, err := n.importPicker.PickLibraryFolder(ctx)
		if !nativeSelection(ctx, selected, err, emit) {
			return
		}
		start()
		result = n.importDirectory(parent, ctx, entry, library, selected, input, emit, progress, idle.Stop)
	} else {
		start()
		// An unauthenticated or revoked picker completion is discarded before
		// opening any destination descriptor.
		file, failure := library.File(ctx, input.Document, input.Version, input.Path)
		idle.Stop()
		if failure != nil {
			_ = emit(nativeError(failure))
			return
		}
		selected, err := n.savePicker.PickLibrarySave(ctx, path.Base(file.Path))
		if !nativeSelection(ctx, selected, err, emit) {
			return
		}
		start()
		result = n.saveFile(ctx, entry, library, selected, input.Version, file, emit, progress)
	}
	n.mu.Lock()
	userCancelled := entry.cancelled
	entry.finalized = true
	n.mu.Unlock()
	if result.Phase == "error" && userCancelled && (result.Code == "TRANSFER_INTERRUPTED" || result.Code == "UNAUTHENTICATED") {
		result = nativeProgress{Phase: "cancelled"}
	}
	_ = emit(result)
}

func nativeSelection(ctx context.Context, selected string, err error, emit func(nativeProgress) error) bool {
	switch {
	case ctx.Err() != nil || selected == "" && err == nil:
		_ = emit(nativeProgress{Phase: "cancelled"})
	case err != nil:
		_ = emit(nativeProgress{Phase: "error", Code: "NATIVE_PICKER_UNAVAILABLE"})
	default:
		return true
	}
	return false
}

func nativeError(failure *router.Failure) nativeProgress {
	return nativeProgress{Phase: "error", Code: failure.Error.Code}
}

func (n *libraryNative) cancel(w http.ResponseWriter, r *http.Request, access router.Access, input libraryNativeRequest) {
	identity, err := access.Current(r.Context())
	if err != nil {
		writePanelFailure(w, r, consoleFailure(401, "UNAUTHENTICATED", contracts.ActionDenied))
		return
	}
	n.mu.Lock()
	entry := n.active[input.Reference]
	matched := entry != nil && entry.principal == identity.PrincipalRef && entry.subject == identity.SubjectID &&
		entry.workspace == input.Workspace && entry.origin == access.ShellOrigin && access.Ingress == router.Desktop
	if matched && !entry.finalized {
		entry.cancelled = true
		entry.cancel()
	}
	n.mu.Unlock()
	if !matched {
		writePanelFailure(w, r, consoleFailure(403, "DENIED", contracts.ActionDenied))
		return
	}
	writeCockpitJSON(w, http.StatusOK, nativeProgress{Reference: input.Reference, Phase: "cancelling"})
}

func (n *libraryNative) saveFile(ctx context.Context, entry *libraryTransfer, library *router.NativeLibrary,
	selected, version string, file router.NativeFile, emit, progress func(nativeProgress) error) nativeProgress {
	save, err := files.OpenNativeSave(selected, n.private)
	if err != nil {
		return nativeSaveError(ctx, err)
	}
	defer save.Close()
	if err := emit(nativeProgress{Phase: "saving"}); err != nil {
		return nativeProgress{Phase: "error", Code: "TRANSFER_INTERRUPTED"}
	}
	result, failure := library.Download(ctx, version, file)
	if failure != nil {
		return nativeError(failure)
	}
	if result.Download != nil {
		defer result.Download.Close()
	}
	if result.Status != http.StatusOK || result.Download == nil || result.Header.Get("ETag") != file.ETag {
		return nativeProgress{Phase: "error", Code: "FILE_INTEGRITY"}
	}
	if length := result.Header.Get("Content-Length"); length != "" && length != strconv.FormatInt(file.Size, 10) {
		return nativeProgress{Phase: "error", Code: "FILE_INTEGRITY"}
	}
	err = save.Write(ctx, result.Download, file.Size, file.Digest, entry.ref, func(bytes int64) error {
		return progress(nativeProgress{Phase: "saving", Bytes: strconv.FormatInt(bytes, 10)})
	}, func(publish func() error) error {
		var result error
		err := n.sessions.WithCurrent(ctx, func(session auth.Session) {
			n.mu.Lock()
			defer n.mu.Unlock()
			if entry.cancelled || ctx.Err() != nil || entry.principal != session.PrincipalRef || entry.subject != session.SubjectID {
				result = context.Canceled
				return
			}
			result = publish()
			if result == nil {
				entry.finalized = true
			}
		})
		if err != nil {
			return err
		}
		return result
	})
	if err != nil {
		return nativeSaveError(ctx, err)
	}
	return nativeProgress{Phase: "saved", Bytes: strconv.FormatInt(file.Size, 10)}
}

func nativeSaveError(ctx context.Context, err error) nativeProgress {
	code := "NATIVE_SAVE_FAILED"
	switch {
	case ctx.Err() != nil:
		code = "TRANSFER_INTERRUPTED"
	case errors.Is(err, files.ErrNativeSaveConflict):
		code = "FILE_EXISTS"
	case errors.Is(err, files.ErrNativeSaveIntegrity):
		code = "FILE_INTEGRITY"
	}
	return nativeProgress{Phase: "error", Code: code}
}

func (n *libraryNative) importDirectory(parent, ctx context.Context, entry *libraryTransfer, library *router.NativeLibrary,
	selected string, input libraryNativeRequest, emit, progress func(nativeProgress) error, stopChunks func() bool) (finish nativeProgress) {
	if err := emit(nativeProgress{Phase: "scanning"}); err != nil {
		return nativeProgress{Phase: "error", Code: "TRANSFER_INTERRUPTED"}
	}
	tree, err := files.ScanNativeImport(ctx, selected, n.private)
	if err != nil {
		code := "INVALID_FOLDER"
		if errors.Is(err, files.ErrNativeEmptyDirectory) {
			code = "EMPTY_DIRECTORY"
		}
		if ctx.Err() != nil {
			code = "TRANSFER_INTERRUPTED"
		}
		return nativeProgress{Phase: "error", Code: code}
	}
	defer tree.Close()
	upload, failure := library.CreateUpload(ctx, input.Project)
	if failure != nil {
		return nativeError(failure)
	}
	sealingStarted := false
	defer func() {
		if sealingStarted || parent.Err() != nil {
			return
		}
		cleanup, cancel := context.WithTimeout(parent, 4*time.Second)
		defer cancel()
		if failure := upload.Abandon(cleanup); failure != nil {
			finish = nativeError(failure)
		}
	}()
	var accepted int64
	count := 0
	var rejection *router.Failure
	err = tree.Stream(ctx, func(relative string, offset, length int64, data []byte) error {
		rejection = upload.Put(ctx, relative, offset, length, data)
		if rejection != nil {
			return errors.New("upload rejected")
		}
		accepted += int64(len(data))
		if offset+int64(len(data)) == length {
			count++
		}
		return progress(nativeProgress{Phase: "uploading", Bytes: strconv.FormatInt(accepted, 10), Files: count})
	})
	if err != nil {
		if rejection != nil {
			return nativeError(rejection)
		}
		code := "INVALID_FOLDER"
		if ctx.Err() != nil {
			code = "TRANSFER_INTERRUPTED"
		}
		return nativeProgress{Phase: "error", Code: code}
	}
	if !stopChunks() || ctx.Err() != nil {
		return nativeProgress{Phase: "error", Code: "TRANSFER_INTERRUPTED"}
	}
	sealingStarted = true
	ctx, cancel := context.WithTimeout(ctx, libraryNativeImportTimeout)
	defer cancel()
	if failure := upload.Complete(ctx, accepted); failure != nil {
		return nativeError(failure)
	}
	for {
		sealed, failure := upload.Sealed(ctx)
		if failure != nil {
			return nativeError(failure)
		}
		if sealed {
			break
		}
		if !waitNativeJob(ctx) {
			return nativeProgress{Phase: "error", Code: "TRANSFER_INTERRUPTED"}
		}
	}
	if ctx.Err() != nil {
		return nativeProgress{Phase: "error", Code: "TRANSFER_INTERRUPTED"}
	}
	replacing := input.Draft != ""
	nextPhase, donePhase := "importing", "imported"
	if replacing {
		nextPhase, donePhase = "replacing", "replaced"
	}
	if err := emit(nativeProgress{Phase: nextPhase, Files: count}); err != nil {
		return nativeProgress{Phase: "error", Code: "TRANSFER_INTERRUPTED"}
	}
	var job string
	var failure2 *router.Failure
	if replacing {
		job, failure2 = upload.ReplaceDraft(ctx, input.Draft, input.IfMatch, input.Title, input.DefaultPage)
		if failure2 != nil && failure2.Error.Code == "OUTCOME_UNKNOWN" {
			resolve, cancel := context.WithTimeout(parent, 4*time.Second)
			job, failure2 = upload.ReplaceDraftOutcome(resolve)
			cancel()
		}
	} else {
		job, failure2 = upload.Publish(ctx, input.Project, input.Title)
		if failure2 != nil && failure2.Error.Code == "OUTCOME_UNKNOWN" {
			resolve, cancel := context.WithTimeout(parent, 4*time.Second)
			job, failure2 = upload.PublishOutcome(resolve)
			cancel()
		}
	}
	if failure2 != nil {
		return nativeError(failure2)
	}
	if job == "" {
		return nativeProgress{Phase: donePhase, Files: count}
	}
	if err := emit(nativeProgress{Phase: nextPhase, Files: count, Job: job}); err != nil {
		return nativeProgress{Phase: "error", Code: "TRANSFER_INTERRUPTED", Job: job}
	}
	for {
		n.mu.Lock()
		userCancelled := entry.cancelled
		n.mu.Unlock()
		if userCancelled {
			check, cancel := context.WithTimeout(parent, 4*time.Second)
			failure := library.CancelJob(check, job, entry.cancelKey)
			cancel()
			if failure != nil {
				return nativeError(failure)
			}
			stateCtx, release := context.WithTimeout(parent, 4*time.Second)
			state, failure := library.Job(stateCtx, job)
			release()
			if failure != nil {
				return nativeError(failure)
			}
			return nativeProgress{Phase: "cancel_requested", Job: job, Code: state}
		}
		if ctx.Err() != nil {
			return nativeProgress{Phase: "error", Code: "TRANSFER_INTERRUPTED", Job: job}
		}
		// The import deadline and session context bound Job polling.
		state, failure := library.Job(ctx, job)
		if failure != nil && ctx.Err() == nil {
			return nativeError(failure)
		}
		switch state {
		case "completed":
			return nativeProgress{Phase: donePhase, Job: job, Files: count}
		case "cancelled":
			return nativeProgress{Phase: "cancelled", Job: job}
		case "failed":
			return nativeProgress{Phase: "error", Code: "IMPORT_FAILED", Job: job}
		}
		waitNativeJob(ctx)
	}
}

func waitNativeJob(ctx context.Context) bool {
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
