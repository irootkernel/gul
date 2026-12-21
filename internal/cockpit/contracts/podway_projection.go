package contracts

import "regexp"

var podwayArchiveToken = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

const (
	podwayHeader  = "schema workspace session session_location session_revision"
	podwayStatus  = "schema workspace workspace_sequence lifecycle retained_group_count trace_length"
	podwayScope   = "kind group_execution_id definition_digest"
	podwayGroup   = "activation_sequence execution definition_digest design_attempt predecessor outcome closure_cause decision_entries_total"
	podwayBinding = "item revision value_digest"
	podwayArchive = "session_id task_title lifecycle session_revision archive_slot archived_at_ms archived_workspace_revision"
)

func podwayObject(out, doc object, key string, project func(object) object) {
	switch value := doc[key].(type) {
	case object:
		out[key] = project(value)
	case nil:
		if _, present := doc[key]; present {
			out[key] = nil
		}
	}
}

func podwayAttempt(doc object) object {
	out := scalars(doc, "session base_digest node attempt")
	nestedScalars(out, doc, "scope", podwayScope)
	return out
}

func podwayStatusFields(out, doc object) bool {
	podwayObject(out, doc, "cursor", func(cursor object) object {
		view := scalars(cursor, "session session_revision goal_revision selected_group")
		podwayObject(view, cursor, "attempt", podwayAttempt)
		return view
	})
	nestedScalars(out, doc, "base", "id version digest goal_tracking")
	if items, present := doc["items"]; present && items == nil {
		out["items"] = nil
		return true
	}
	return projectRows(out, doc, "items", func(item object) object {
		return scalars(item, "item revision recorded")
	})
}

func projectPodwayStatus(doc object) (object, bool) {
	out := scalars(doc, podwayStatus)
	return out, podwayStatusFields(out, doc)
}

func projectPodwayObserve(doc object) (object, bool) {
	out := scalars(doc, podwayStatus+" title decision_entry next_decision_entry remaining_activations remaining_attempts")
	status := podwayStatusFields(out, doc)
	nestedScalars(out, doc, "selection", "execution definition_digest outcome terminal_attempt")
	switch blockers := doc["open_blockers"].(type) {
	case nil:
		if _, present := doc["open_blockers"]; present {
			out["open_blockers"] = nil
		}
	case []any:
		ids := make([]any, 0, len(blockers))
		for _, blocker := range blockers {
			if id, ok := blocker.(string); ok {
				ids = append(ids, id)
			}
		}
		out["open_blockers"] = ids
	}
	counters := projectRows(out, doc, "counters", func(counter object) object {
		return scalars(counter, "scope node attempt_count decision_entry")
	})
	podwayObject(out, doc, "goal", func(goal object) object {
		view := scalars(goal, "statement revision outcome")
		projectRows(view, goal, "criteria", func(criterion object) object {
			return scalars(criterion, "id statement status")
		})
		return view
	})
	podwayObject(out, doc, "guidance", func(guidance object) object {
		view := scalars(guidance, "ready")
		projectRows(view, guidance, "items", func(item object) object {
			return scalars(item, "item required satisfied")
		})
		return view
	})
	return out, status && counters
}

func projectPodwayDAG(doc object) (object, bool) {
	out := scalars(doc, podwayHeader)
	podwayObject(out, doc, "detail", func(detail object) object {
		view := scalars(detail, "definition_digest projection_digest")
		nestedScalars(view, detail, "scope", podwayScope)
		return view
	})
	graph, ok := doc["graph"].(object)
	if !ok {
		return nil, false
	}
	view := scalars(graph, "schema entry definition_digest")
	nodes := projectRows(view, graph, "nodes", func(node object) object {
		return scalars(node, "id use type entry terminal manual_rework_target manual_rework_before_first_activation")
	})
	edges := projectRows(view, graph, "edges", func(edge object) object {
		return scalars(edge, "from to effect option")
	})
	nestedScalars(view, graph, "execution_group", "anchor success_return")
	out["graph"] = view
	return out, nodes && edges
}

func podwayRowPage(doc object, project func(object) object) (object, bool) {
	out := scalars(doc, podwayHeader+" total truncated")
	return out, projectRows(out, doc, "rows", project)
}

func podwayAttemptRow(doc object) object {
	out := scalars(doc, "lifecycle validity opened_at closed_at reason decision_entry selected_group trace_sequence blocker_count")
	podwayObject(out, doc, "attempt", podwayAttempt)
	podwayObject(out, doc, "decision", func(decision object) object {
		view := scalars(decision, "option reason")
		nestedScalars(view, decision, "goal_assessment", "revision outcome")
		return view
	})
	projectRows(out, doc, "items", func(item object) object {
		return scalars(item, "item item_type revision recorded")
	})
	return out
}

func projectPodwayAttempts(doc object) (object, bool) {
	return podwayRowPage(doc, podwayAttemptRow)
}

func projectPodwayBlockers(doc object) (object, bool) {
	out, ok := podwayRowPage(doc, func(row object) object {
		return scalars(row, "blocker_id attempt_id state reason created_at resolved_at")
	})
	podwayObject(out, doc, "attempt", podwayAttempt)
	return out, ok
}

func podwayClosure(doc object) object {
	out := scalars(doc, "cause closed_at")
	podwayObject(out, doc, "source", podwayAttempt)
	nestedScalars(out, doc, "feedback", "reason text")
	return out
}

func projectPodwayGoals(doc object) (object, bool) {
	return podwayRowPage(doc, func(row object) object {
		out := scalars(row, "goal_revision predecessor")
		podwayObject(out, row, "successor", podwayAttempt)
		podwayObject(out, row, "closure", podwayClosure)
		return out
	})
}

func projectPodwayGroups(doc object) (object, bool) {
	return podwayRowPage(doc, func(row object) object { return scalars(row, podwayGroup) })
}

func projectPodwayGroup(doc object) (object, bool) {
	out, ok := podwayRowPage(doc, func(row object) object {
		view := scalars(row, "entry_ordinal choice reason")
		podwayObject(view, row, "attempt", podwayAttempt)
		nestedScalars(view, row, "goal_assessment", "revision outcome")
		projectRows(view, row, "assessment", func(evidence object) object {
			entry := object{}
			podwayObject(entry, evidence, "source", podwayAttempt)
			projectRows(entry, evidence, "items", func(item object) object {
				binding := object{}
				nestedScalars(binding, item, "binding", podwayBinding)
				return binding
			})
			return entry
		})
		projectRows(view, row, "guard_bindings", func(guard object) object {
			entry := object{}
			podwayObject(entry, guard, "source", podwayAttempt)
			nestedScalars(entry, guard, "binding", podwayBinding)
			return entry
		})
		return view
	})
	podwayObject(out, doc, "group", func(group object) object {
		view := scalars(group, "base_digest anchor goal_revision terminal_attempt")
		nestedScalars(view, group, "summary", podwayGroup)
		podwayObject(view, group, "closure", podwayClosure)
		return view
	})
	return out, ok
}

func projectPodwayPriorWork(doc object) (object, bool) {
	out, ok := podwayRowPage(doc, func(row object) object {
		view := scalars(row, "choice rationale")
		podwayObject(view, row, "source", func(source object) object {
			entry := object{}
			nestedScalars(entry, source, "group", "execution definition_digest")
			podwayObject(entry, source, "attempt", podwayAttempt)
			nestedScalars(entry, source, "item", podwayBinding)
			return entry
		})
		return view
	})
	podwayObject(out, doc, "group", func(group object) object {
		view := scalars(group, "activation_sequence execution definition_digest goal_revision")
		podwayObject(view, group, "design_attempt", podwayAttempt)
		nestedScalars(view, group, "predecessor", "execution definition_digest")
		return view
	})
	return out, ok
}

func projectPodwayArchiveList(doc object) (object, bool) {
	if rows, ok := doc["sessions"].([]any); ok && len(rows) > 256 {
		return nil, false
	}
	out := scalars(doc, "schema count truncated")
	nestedScalars(out, doc, "oldest", podwayArchive)
	return out, projectRows(out, doc, "sessions", func(row object) object {
		return scalars(row, podwayArchive)
	})
}

func projectPodwayArchivePage(doc object) (object, bool) {
	out := scalars(doc, "schema total truncated")
	return out, projectRows(out, doc, "sessions", func(row object) object {
		return scalars(row, podwayArchive)
	})
}

func projectPodwayArchiveShow(doc object) (object, bool) {
	out := scalars(doc, "schema")
	nestedScalars(out, doc, "archive", podwayArchive)
	nestedScalars(out, doc, "disposition", "kind reason summary recorded_at successor_session_id")
	observation, ok := doc["observation"].(object)
	if !ok || textField(observation, "schema") != podwayObserveV8 {
		return nil, false
	}
	out["observation"], ok = projectPodwayObserve(observation)
	podwayObject(out, doc, "attempt_history", func(history object) object {
		view := scalars(history, "trace_length")
		projectRows(view, history, "attempts", podwayAttemptRow)
		return view
	})
	return out, ok
}

// projectPodwaySessionContext projects podway.session-context-result/v1 for
// both local and remote browser ingresses, filtering context_refs strictly
// through publicContextRefsFromAny and failing closed when context_refs is
// missing or malformed.
func projectPodwaySessionContext(doc object) (object, bool) {
	if textField(doc, "schema") != PodwaySessionContextV1 ||
		!ConsoleUUID(textField(doc, "workspace")) ||
		!ConsoleUUID(textField(doc, "session")) ||
		!oneOf(textField(doc, "session_location"), "current", "archived") {
		return nil, false
	}
	refs, ok := publicContextRefsFromAny(doc["context_refs"])
	if !ok {
		return nil, false
	}
	out := scalars(doc, "schema workspace session session_location")
	if sessionRef := textField(doc, "session_ref"); sessionRef != "" {
		if !ValidPublicContextRef(sessionRef) {
			return nil, false
		}
		out["session_ref"] = sessionRef
	}
	out["context_refs"] = refs
	return out, true
}
