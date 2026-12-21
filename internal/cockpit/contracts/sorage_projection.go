package contracts

import (
	"encoding/json"
	"strings"
)

// Closed recursive DTO projections for Sorage Gate K6 /api/v1 (R3-09, R1-32).
// Host paths (Project bindings[].directory / physicalPath, unregistered
// senderPathSnapshot / senderPath / senderWorkspaceKey, artifact storageKey /
// localPath, Vault/config/log host paths) and native error text are stripped on
// every ingress.

type sorageValueProjection func(any) (any, bool)

// sorageRemoteProjections covers every remote-admitted Sorage read and
// JSON-returning mutation. Non-object responses (project.list array,
// handoff.events array, handoff.review_note.get nullable object) are projected
// through the same closed allowlists.
var sorageRemoteProjections = map[string]sorageValueProjection{
	"runtime.identity":           sorageObject(projectSorageIdentity),
	"runtime.changes":            sorageObject(projectSorageRuntimeChanges),
	"project.list":               projectSorageProjectList,
	"project.get":                sorageObject(projectSorageProjectDetail),
	"handoff.list":               sorageObject(projectSorageHandoffList),
	"handoff.get":                sorageObject(projectSorageHandoff),
	"handoff.artifact":           sorageObject(projectSorageArtifactEnvelope),
	"handoff.review_note.get":    projectSorageNullableReviewNote,
	"handoff.events":             projectSorageHandoffEvents,
	"memo.list":                  sorageObject(projectSorageMemoList),
	"memo.get":                   sorageObject(projectSorageMemoDetail),
	"channel.list":               sorageObject(projectSorageChannelList),
	"channel.get":                sorageObject(projectSorageChannelDetail),
	"channel.messages":           sorageObject(projectSorageChannelMessages),
	"handoff.accept":             sorageObject(projectSorageTerminalOutcome),
	"handoff.decline":            sorageObject(projectSorageTerminalOutcome),
	"handoff.pin":                sorageObject(projectSorageRetentionOutcome),
	"handoff.unpin":              sorageObject(projectSorageRetentionOutcome),
	"handoff.archive":            sorageObject(projectSorageRetentionOutcome),
	"handoff.unarchive":          sorageObject(projectSorageRetentionOutcome),
	"handoff.deletion_request":   sorageObject(projectSorageRetentionOutcome),
	"handoff.deletion_approve":   sorageObject(projectSorageRetentionOutcome),
	"handoff.deletion_reject":    sorageObject(projectSorageRetentionOutcome),
	"handoff.review_note.remove": sorageObject(projectSorageReviewNoteRemoved),
	"memo.add":                   sorageObject(projectSorageMemoReceipt),
	"memo.update":                sorageObject(projectSorageMemoReceipt),
	"memo.done":                  sorageObject(projectSorageMemoReceipt),
	"memo.dismiss":               sorageObject(projectSorageMemoReceipt),
	"memo.reopen":                sorageObject(projectSorageMemoReceipt),
}

// sorageLocalOnlyProjections covers Mac-local admin_config operations so local
// and desktop browsers still receive closed, path-free DTOs.
var sorageLocalOnlyProjections = map[string]sorageValueProjection{
	"config.update":       sorageObject(projectSorageConfigUpdate),
	"runtime.reload":      sorageObject(projectSorageRuntimeReload),
	"runtime.restart":     sorageObject(projectSorageRuntimeRestart),
	"backup.enable":       sorageObject(projectSorageBackupConfig),
	"backup.disable":      sorageObject(projectSorageBackupConfig),
	"backup.enable_push":  sorageObject(projectSorageBackupConfig),
	"backup.disable_push": sorageObject(projectSorageBackupConfig),
}

func sorageObject(fn readProjection) sorageValueProjection {
	return func(value any) (any, bool) {
		doc, ok := value.(object)
		if !ok {
			return nil, false
		}
		return fn(doc)
	}
}

func hasSorageRemoteProjection(id, schema string) bool {
	return schema == sorageSchema && sorageRemoteProjections[id] != nil
}

func projectSorageValue(result ReadResult, remote bool) (any, error) {
	if !result.hasData || result.meta.Schema != sorageSchema {
		return nil, ErrRemoteProjection
	}
	if remote && !result.remote {
		return nil, ErrRemoteProjection
	}
	fn := sorageRemoteProjections[result.id]
	if fn == nil && !remote {
		fn = sorageLocalOnlyProjections[result.id]
	}
	if fn == nil {
		return nil, ErrRemoteProjection
	}
	projected, ok := fn(result.data)
	if !ok {
		return nil, ErrRemoteProjection
	}
	return projected, nil
}

// sorageScalars copies named scalar fields while stripping absolute host paths
// and private references (including percent-encoded forms).
func sorageScalars(doc object, names string) object {
	out := scalars(doc, names)
	for key, value := range out {
		if text, ok := value.(string); ok && haepariUnsafe(text) {
			delete(out, key)
		}
	}
	return out
}

// sorageText copies user-authored display text fields (title, body, displayName,
// projectDisplayName, description, bodyPreview) dropping private refs, redacting
// real OS host paths via RedactHostPaths (preserving non-host slash strings like
// "/api/v1/memos"), or applying full redactDisplayPaths when redactAllPaths is
// true (for system-authored warning text).
func sorageText(out, doc object, redactAllPaths bool, fields ...string) {
	for _, field := range fields {
		value, present := doc[field]
		if !present {
			continue
		}
		if value == nil {
			out[field] = nil
			continue
		}
		text, ok := value.(string)
		if !ok || IsPrivateRef(text) {
			continue
		}
		if redactAllPaths {
			text = redactDisplayPaths(text)
		} else {
			text = RedactHostPaths(text)
		}
		out[field] = text
	}
}

func sorageStringSlice(value any) ([]any, bool) {
	raw, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(raw))
	for _, item := range raw {
		text, ok := item.(string)
		if !ok {
			return nil, false
		}
		if !haepariUnsafe(text) {
			out = append(out, text)
		}
	}
	return out, true
}

func projectSorageIdentity(doc object) (object, bool) {
	return sorageScalars(doc, "installationId version"), true
}

func projectSorageRuntimeChanges(doc object) (object, bool) {
	out := sorageScalars(doc, "epoch marker")
	if epoch, ok := out["epoch"].(string); !ok || strings.TrimSpace(epoch) == "" {
		return nil, false
	}
	if marker, ok := out["marker"].(string); !ok || strings.TrimSpace(marker) == "" {
		return nil, false
	}
	domDoc, ok := doc["domains"].(object)
	if !ok {
		return nil, false
	}
	domains := sorageScalars(domDoc, "handoffs memos channels")
	for _, key := range []string{"handoffs", "memos", "channels"} {
		if v, ok := domains[key].(string); !ok || strings.TrimSpace(v) == "" {
			return nil, false
		}
	}
	out["domains"] = domains
	return out, true
}

func projectSorageProject(doc object) (object, bool) {
	out := sorageScalars(doc, "id slug status archived createdAt updatedAt")
	sorageText(out, doc, false, "displayName", "description")
	return out, true
}

func projectSorageProjectList(value any) (any, bool) {
	rows, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(rows))
	for _, item := range rows {
		row, ok := item.(object)
		if !ok {
			return nil, false
		}
		projDoc, ok := row["project"].(object)
		if !ok {
			return nil, false
		}
		proj, ok := projectSorageProject(projDoc)
		if !ok {
			return nil, false
		}
		entry := sorageScalars(row, "bindingCount unbound")
		entry["project"] = proj
		out = append(out, entry)
	}
	return out, true
}

func projectSorageProjectDetail(doc object) (object, bool) {
	projDoc, ok := doc["project"].(object)
	if !ok {
		return nil, false
	}
	proj, ok := projectSorageProject(projDoc)
	if !ok {
		return nil, false
	}
	out := object{"project": proj}
	// Strip host paths (bindings[].directory, bindings[].physicalPath) and
	// bindings[].installationId completely (R3-09).
	if rawBindings, present := doc["bindings"]; present {
		bindings, ok := rawBindings.([]any)
		if !ok {
			return nil, false
		}
		projected := make([]any, 0, len(bindings))
		for _, item := range bindings {
			b, ok := item.(object)
			if !ok {
				return nil, false
			}
			projected = append(projected, sorageScalars(b, "id projectId bindingKind createdAt updatedAt"))
		}
		out["bindings"] = projected
		out["bindingCount"] = len(projected)
	}
	return out, true
}

func projectSorageArtifactSummary(doc object) (object, bool) {
	// Never copy storageKey or localPath (R3-09).
	out := sorageScalars(doc, "id mimeType sizeBytes sha256 materialized")
	if name, ok := doc["originalName"].(string); ok && !IsPrivateRef(name) && !ContainsAbsolutePath(name) && !strings.ContainsAny(name, `/\`) {
		out["originalName"] = name
	}
	return out, true
}

func projectSorageArtifactEnvelope(doc object) (object, bool) {
	out := object{}
	val, present := doc["artifact"]
	if !present || val == nil {
		out["artifact"] = nil
		return out, true
	}
	artDoc, ok := val.(object)
	if !ok {
		return nil, false
	}
	art, ok := projectSorageArtifactSummary(artDoc)
	if !ok {
		return nil, false
	}
	out["artifact"] = art
	return out, true
}

func projectSorageHandoff(doc object) (object, bool) {
	// Deliberately omits senderPathSnapshot, senderPath, senderWorkspacePath,
	// senderWorkspaceKey, sender.workspacePath, vaultPath, localPath (R3-09).
	out := sorageScalars(doc, "id dispatchGroupId supersedesHandoffId senderKind senderProjectId senderProjectSlug recipientProjectId recipientProjectSlug revision rowVersion reviewState firstFetchedAt reviewEngagedAt pinned archivedAt deletedAt createdAt updatedAt pendingDeletionRequest hasReviewNote consecutiveNoChangeResolutions")
	sorageText(out, doc, false, "title")
	if next, ok := doc["nextActors"].(object); ok {
		out["nextActors"] = sorageScalars(next, "reviewNextActor administrativeNextActor")
	}
	if readEv, ok := doc["read"].(object); ok {
		out["read"] = sorageScalars(readEv, "revision status readAt")
	}
	if procEv, ok := doc["processing"].(object); ok {
		out["processing"] = sorageScalars(procEv, "revision status startedAt completedAt")
	}
	if val, present := doc["comment"]; present {
		if val == nil {
			out["comment"] = nil
		} else if cDoc, ok := val.(object); ok {
			out["comment"] = sorageScalars(cDoc, "handoffId authorKind authorProjectId targetRevision purpose active createdAt updatedAt")
		}
	}
	if val, present := doc["currentArtifact"]; present {
		if val == nil {
			out["currentArtifact"] = nil
		} else if aDoc, ok := val.(object); ok {
			art, ok := projectSorageArtifactSummary(aDoc)
			if !ok {
				return nil, false
			}
			out["currentArtifact"] = art
		} else {
			return nil, false
		}
	}
	if refs := publicContextRefs(doc["context_refs"]); refs != nil {
		out["context_refs"] = refs
	}
	return out, true
}

func projectSorageHandoffList(doc object) (object, bool) {
	out := object{}
	if next, present := doc["nextCursor"]; present {
		switch v := next.(type) {
		case nil:
			out["nextCursor"] = nil
		case string:
			if !haepariUnsafe(v) {
				out["nextCursor"] = v
			} else {
				out["nextCursor"] = nil
			}
		default:
			return nil, false
		}
	}
	rawList, present := doc["handoffs"]
	if !present || rawList == nil {
		out["handoffs"] = []any{}
		return out, true
	}
	rows, ok := rawList.([]any)
	if !ok {
		return nil, false
	}
	projected := make([]any, 0, len(rows))
	for _, item := range rows {
		row, ok := item.(object)
		if !ok {
			return nil, false
		}
		h, ok := projectSorageHandoff(row)
		if !ok {
			return nil, false
		}
		projected = append(projected, h)
	}
	out["handoffs"] = projected
	return out, true
}

func projectSorageNullableReviewNote(value any) (any, bool) {
	if value == nil {
		return nil, true
	}
	doc, ok := value.(object)
	if !ok {
		return nil, false
	}
	out := sorageScalars(doc, "id handoffId authorKind authorProjectId targetRevision createdAt updatedAt")
	sorageText(out, doc, false, "body")
	return out, true
}

func projectSorageHandoffEvents(value any) (any, bool) {
	rows, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(rows))
	for _, item := range rows {
		row, ok := item.(object)
		if !ok {
			return nil, false
		}
		out = append(out, sorageScalars(row, "id eventType actorKind actorId rowVersion createdAt"))
	}
	return out, true
}

func projectSorageMemoUser(value any) (any, bool) {
	if value == nil {
		return nil, true
	}
	doc, ok := value.(object)
	if !ok {
		return nil, false
	}
	return sorageScalars(doc, "kind id"), true
}

func projectSorageMemoDetail(doc object) (object, bool) {
	out := sorageScalars(doc, "id projectId state rowVersion createdAt updatedAt closedAt")
	sorageText(out, doc, false, "title")
	sorageText(out, doc, false, "body")
	for _, key := range []string{"createdBy", "updatedBy", "closedBy"} {
		if val, present := doc[key]; present {
			u, ok := projectSorageMemoUser(val)
			if !ok {
				return nil, false
			}
			out[key] = u
		}
	}
	if refs := publicContextRefs(doc["context_refs"]); refs != nil {
		out["context_refs"] = refs
	}
	return out, true
}

func projectSorageMemoSummary(doc object) (object, bool) {
	out := sorageScalars(doc, "id projectId state rowVersion createdAt updatedAt closedAt projectSlug projectStatus bodyPreviewTruncated")
	sorageText(out, doc, false, "title", "projectDisplayName")
	sorageText(out, doc, false, "bodyPreview")
	if refs := publicContextRefs(doc["context_refs"]); refs != nil {
		out["context_refs"] = refs
	}
	return out, true
}

func projectSorageMemoList(doc object) (object, bool) {
	out := object{}
	if next, present := doc["nextCursor"]; present {
		switch v := next.(type) {
		case nil:
			out["nextCursor"] = nil
		case string:
			if !haepariUnsafe(v) {
				out["nextCursor"] = v
			} else {
				out["nextCursor"] = nil
			}
		default:
			return nil, false
		}
	}
	rawItems, present := doc["items"]
	if !present || rawItems == nil {
		out["items"] = []any{}
		return out, true
	}
	rows, ok := rawItems.([]any)
	if !ok {
		return nil, false
	}
	projected := make([]any, 0, len(rows))
	for _, item := range rows {
		row, ok := item.(object)
		if !ok {
			return nil, false
		}
		m, ok := projectSorageMemoSummary(row)
		if !ok {
			return nil, false
		}
		projected = append(projected, m)
	}
	out["items"] = projected
	return out, true
}

func projectSorageMemoReceipt(doc object) (object, bool) {
	memoDoc, ok := doc["memo"].(object)
	if !ok {
		return nil, false
	}
	memo, ok := projectSorageMemoDetail(memoDoc)
	if !ok {
		return nil, false
	}
	out := sorageScalars(doc, "changed replayed")
	out["memo"] = memo
	return out, true
}

func projectSorageTerminalOutcome(doc object) (object, bool) {
	return sorageScalars(doc, "handoffId reviewState revision rowVersion acceptedRevision"), true
}

func projectSorageRetentionOutcome(doc object) (object, bool) {
	out := sorageScalars(doc, "handoffId reviewState rowVersion pinned archived deleted replayed")
	sorageText(out, doc, true, "warning")
	return out, true
}

func projectSorageReviewNoteRemoved(doc object) (object, bool) {
	hDoc, ok := doc["handoff"].(object)
	if !ok {
		return nil, false
	}
	return object{"handoff": sorageScalars(hDoc, "id reviewState rowVersion revision")}, true
}

func projectSorageConfigUpdate(doc object) (object, bool) {
	out := sorageScalars(doc, "key configRevision etag")
	if val, present := doc["value"]; present {
		switch v := val.(type) {
		case string:
			if !haepariUnsafe(v) {
				out["value"] = v
			}
		case bool, json.Number, nil:
			out["value"] = v
		}
	}
	return out, true
}

func projectSorageRuntimeReload(doc object) (object, bool) {
	out := object{}
	for _, field := range []string{"applied", "restartRequired"} {
		if raw, present := doc[field]; present {
			list, ok := sorageStringSlice(raw)
			if !ok {
				return nil, false
			}
			out[field] = list
		}
	}
	return out, true
}

func projectSorageRuntimeRestart(doc object) (object, bool) {
	return sorageScalars(doc, "restarting"), true
}

func projectSorageBackupConfig(doc object) (object, bool) {
	gb, ok := doc["gitBackup"].(object)
	if !ok {
		return nil, false
	}
	projected := sorageScalars(gb, "enabled largeArtifactWarningBytes")
	if sched, ok := gb["schedule"].(object); ok {
		projected["schedule"] = sorageScalars(sched, "at timezone catchUpAfterMissedRun")
	}
	if push, ok := gb["push"].(object); ok {
		projected["push"] = sorageScalars(push, "enabled remote branch")
	}
	return object{"gitBackup": projected}, true
}

func projectSorageChannelSummary(doc object) (object, bool) {
	out := sorageScalars(doc, "id state createdAt closedAt")
	sorageText(out, doc, false, "name", "title", "main")
	return out, true
}

func projectSorageChannelList(doc object) (object, bool) {
	out := object{}
	if next, present := doc["nextCursor"]; present {
		switch v := next.(type) {
		case nil:
			out["nextCursor"] = nil
		case string:
			if !haepariUnsafe(v) {
				out["nextCursor"] = v
			} else {
				out["nextCursor"] = nil
			}
		default:
			return nil, false
		}
	}
	rawItems, present := doc["items"]
	if !present || rawItems == nil {
		out["items"] = []any{}
		return out, true
	}
	rows, ok := rawItems.([]any)
	if !ok {
		return nil, false
	}
	projected := make([]any, 0, len(rows))
	for _, item := range rows {
		row, ok := item.(object)
		if !ok {
			return nil, false
		}
		ch, ok := projectSorageChannelSummary(row)
		if !ok {
			return nil, false
		}
		projected = append(projected, ch)
	}
	out["items"] = projected
	return out, true
}

func projectSorageChannelParticipant(doc object) (object, bool) {
	out := sorageScalars(doc, "role addedAt removedAt")
	sorageText(out, doc, false, "handle")
	return out, true
}

func projectSorageChannelDetail(doc object) (object, bool) {
	chDoc, ok := doc["channel"].(object)
	if !ok {
		return nil, false
	}
	ch := sorageScalars(chDoc, "id state participantCount messageCount unhandledCount createdAt closedAt")
	sorageText(ch, chDoc, false, "name", "title", "main")
	rawParticipants, present := chDoc["participants"]
	if !present || rawParticipants == nil {
		ch["participants"] = []any{}
	} else {
		rows, ok := rawParticipants.([]any)
		if !ok {
			return nil, false
		}
		participants := make([]any, 0, len(rows))
		for _, item := range rows {
			pDoc, ok := item.(object)
			if !ok {
				return nil, false
			}
			p, ok := projectSorageChannelParticipant(pDoc)
			if !ok {
				return nil, false
			}
			participants = append(participants, p)
		}
		ch["participants"] = participants
	}
	return object{"channel": ch}, true
}

func projectSorageChannelMessage(doc object) (object, bool) {
	// Deliberately omits bodyPath (mac_only) on BOTH local and remote ingresses (R3-09).
	out := sorageScalars(doc, "seq kind bodyPending handled handledAt createdAt")
	sorageText(out, doc, false, "from", "to", "ref", "body", "handleNote")
	return out, true
}

func projectSorageChannelMessages(doc object) (object, bool) {
	out := object{}
	rawItems, present := doc["items"]
	if !present || rawItems == nil {
		out["items"] = []any{}
		return out, true
	}
	rows, ok := rawItems.([]any)
	if !ok {
		return nil, false
	}
	projected := make([]any, 0, len(rows))
	for _, item := range rows {
		row, ok := item.(object)
		if !ok {
			return nil, false
		}
		msg, ok := projectSorageChannelMessage(row)
		if !ok {
			return nil, false
		}
		projected = append(projected, msg)
	}
	out["items"] = projected
	return out, true
}
