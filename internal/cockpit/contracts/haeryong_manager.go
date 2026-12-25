package contracts

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	managerAttemptIDPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	managerPersonaIDPattern        = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	managerTopicSlugPattern        = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	managerSHA256Pattern           = regexp.MustCompile(`^[0-9a-f]{64}$`)
	managerCallerRefPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)
	managerHeaderCredentialPattern = regexp.MustCompile(`(?i)(?:\bauthorization\s*[:=]\s*(?:bearer|basic|token)\s+[^\s,;}\]"'\\]+|\bcookie\s*[:=]\s*[^"'\\\r\n]+|\bbearer[\s:+]+[^\s,;}\]"'\\]+)`)
	managerCredentialPattern       = regexp.MustCompile(`(?i)(?:(?:\\?"?(?:authorization|cookie|csrf|grant|secret|client[_-]?secret|access[_-]?token|refresh[_-]?token|id[_-]?token|token|context[_-]ref|principal[_-]ref|api[_-]?key|password|passwd|private[_-]?key|x-gul-[a-z-]+)\\?"?\s*[:=]\s*(?:\\?"[^"\\]*\\?"|'[^']*'|[^\s,;}\]]+))|\b(?:gul-session|gul-actor):[^\s,;}\]]+)`)
	managerHostPathPattern         = regexp.MustCompile(`(?i)(^|[^\pL\pN_])(?:(?:/(?:Users|Volumes|private|var|tmp|etc|home|opt|System|Library|Applications|root)/[^\s"'<>|]+(?:[ \t]+[^\s"'<>|/]+/[^\s"'<>|]*)*)|(?:[a-z]:[/\\][^\s"'<>|]+(?:[ \t]+[^\s"'<>|/\\]+[/\\][^\s"'<>|]*)*)|(?:\\\\[^\s"'<>|]+)|(?:file:[^\s"'<>|]+)|(?:~/[^\s"'<>|]+(?:[ \t]+[^\s"'<>|/]+/[^\s"'<>|]*)*))`)
)

// ManagerAttemptID validates Haeryong EPIC-012 attempt identifiers.
func ManagerAttemptID(text string) bool { return managerAttemptIDPattern.MatchString(text) }

// ManagerPersonaID validates Haeryong EPIC-012 persona identifiers.
func ManagerPersonaID(text string) bool { return managerPersonaIDPattern.MatchString(text) }

// ManagerTopicSlug validates Haeryong EPIC-012 manager note topic slugs.
func ManagerTopicSlug(text string) bool { return managerTopicSlugPattern.MatchString(text) }

// ManagerSHA256 validates lowercase 64-char hex SHA-256 digests.
func ManagerSHA256(text string) bool { return managerSHA256Pattern.MatchString(text) }

// SanitizeManagerText validates UTF-8, strips non-whitespace control characters,
// redacts host filesystem paths and credentials while preserving ordinary
// wiki/markdown prose, and cleanly truncates oversized strings at a UTF-8 rune
// boundary with "…" so one long field never causes an HTTP 502 page failure.
func SanitizeManagerText(text string, maxLen int) (string, bool) {
	if !utf8.ValidString(text) {
		return "", false
	}
	var cleaned strings.Builder
	cleaned.Grow(min(len(text), maxLen+256))
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			continue
		}
		cleaned.WriteRune(r)
	}
	out := cleaned.String()
	// Check decoded representations for obfuscated host paths or credentials.
	probe := out
	for range 3 {
		decoded := strings.ReplaceAll(html.UnescapeString(probe), `\/`, "/")
		decoded = consoleEscape.ReplaceAllStringFunc(decoded, func(escape string) string {
			byteValue, _ := strconv.ParseUint(escape[len(escape)-2:], 16, 8)
			return string([]byte{byte(byteValue)})
		})
		if decoded == probe {
			break
		}
		probe = decoded
	}
	if probe != out && (managerHostPathPattern.MatchString(probe) || managerHeaderCredentialPattern.MatchString(probe) || managerCredentialPattern.MatchString(probe) || consoleCredential.MatchString(probe)) {
		out = probe
	}
	out = managerHeaderCredentialPattern.ReplaceAllString(out, "[redacted]")
	out = managerCredentialPattern.ReplaceAllString(out, "[redacted]")
	out = consoleCredential.ReplaceAllString(out, "[redacted]")
	out = managerHostPathPattern.ReplaceAllString(out, "$1[redacted-path]")
	if maxLen > 0 && len(out) > maxLen {
		const ellipsis = "…"
		if maxLen <= len(ellipsis) {
			return ellipsis[:maxLen], true
		}
		budget := maxLen - len(ellipsis)
		cut := 0
		for i := range out {
			if i > budget {
				break
			}
			cut = i
		}
		if cut == 0 && len(out) > 0 {
			// Ensure progress even if first rune exceeds budget.
			out = ""
		} else {
			out = out[:cut]
		}
		out += ellipsis
	}
	return out, true
}

func managerOptText(doc object, key string, maxLen int) (string, bool) {
	val, present := doc[key]
	if !present || val == nil {
		return "", true
	}
	s, ok := val.(string)
	if !ok {
		return "", false
	}
	return SanitizeManagerText(s, maxLen)
}

func managerOptToken(doc object, key string, maxLen int) (string, bool) {
	val, present := doc[key]
	if !present || val == nil {
		return "", true
	}
	s, ok := val.(string)
	if !ok {
		return "", false
	}
	if s == "" {
		return "", true
	}
	return s, ConsoleToken(s, maxLen)
}

func managerOptCallerRef(doc object, key string) (string, bool) {
	val, present := doc[key]
	if !present || val == nil {
		return "", true
	}
	s, ok := val.(string)
	if !ok {
		return "", false
	}
	if s == "" {
		return "", true
	}
	if !managerCallerRefPattern.MatchString(s) || managerHostPathPattern.MatchString(s) || consoleCredential.MatchString(s) {
		return "", false
	}
	return s, true
}

func managerOptBool(doc object, key string) (*bool, bool) {
	val, present := doc[key]
	if !present || val == nil {
		return nil, true
	}
	b, ok := val.(bool)
	if !ok {
		return nil, false
	}
	return &b, true
}

func managerOptTime(doc object, key string) (*string, bool) {
	val, present := doc[key]
	if !present || val == nil {
		return nil, true
	}
	s, ok := val.(string)
	if !ok {
		return nil, false
	}
	if s == "" {
		return nil, true
	}
	if _, err := time.Parse(time.RFC3339Nano, s); err != nil {
		return nil, false
	}
	return &s, true
}

func managerReqTime(doc object, key string) (string, bool) {
	s, ok := doc[key].(string)
	if !ok || s == "" {
		return "", false
	}
	if _, err := time.Parse(time.RFC3339Nano, s); err != nil {
		return "", false
	}
	return s, true
}

func managerNumber(value any) (json.Number, bool) {
	if !consoleNumber(value) {
		return "", false
	}
	switch v := value.(type) {
	case json.Number:
		return v, true
	case string:
		return json.Number(v), true
	default:
		return "", false
	}
}

func managerCursor(doc object) (any, bool) {
	val, present := doc["next_cursor"]
	if !present || val == nil {
		return nil, true
	}
	s, ok := val.(string)
	if !ok || !ConsoleCursor(s) {
		return nil, false
	}
	return s, true
}

func managerStringList(raw any, validate func(string) bool, maxItems int) ([]string, bool) {
	if raw == nil {
		return []string{}, true
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	limit := min(len(arr), maxItems)
	out := make([]string, 0, limit)
	for _, entry := range arr[:limit] {
		s, ok := entry.(string)
		if !ok || !validate(s) {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func managerOptUUID(doc object, key string) (*string, bool) {
	val, present := doc[key]
	if !present || val == nil {
		return nil, true
	}
	s, ok := val.(string)
	if !ok || !ConsoleUUID(s) {
		return nil, false
	}
	return &s, true
}

func sanitizeWebSearchURL(raw string) (string, bool) {
	if len(raw) > 2048 || !utf8.ValidString(raw) {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false
	}
	u.User = nil
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			lower := strings.ToLower(k)
			if strings.Contains(lower, "token") || strings.Contains(lower, "secret") ||
				strings.Contains(lower, "key") || strings.Contains(lower, "password") ||
				strings.Contains(lower, "auth") || strings.Contains(lower, "sig") {
				q.Set(k, "[redacted]")
			}
		}
		u.RawQuery = q.Encode()
	}
	out := u.String()
	out = consoleCredential.ReplaceAllString(out, "[redacted]")
	return out, true
}

// ProjectHaeryongManagerProviders projects GET /api/v1/manager/providers into a closed DTO.
func ProjectHaeryongManagerProviders(doc map[string]any) (json.RawMessage, error) {
	aiEnabled, ok1 := doc["ai_enabled"].(bool)
	configRev, ok2 := managerNumber(doc["config_revision"])
	dolgoraeConfigured, ok3 := doc["dolgorae_configured"].(bool)
	dolgoraeReady, ok4 := doc["dolgorae_ready"].(bool)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return nil, ErrIncompatible
	}
	defaults := map[string]string{}
	if rawDefaults, present := doc["defaults"]; present && rawDefaults != nil {
		dm, ok := rawDefaults.(object)
		if !ok {
			return nil, ErrIncompatible
		}
		for k, v := range dm {
			if !slices.Contains([]string{"judgment", "manager", "workspace_writing"}, k) {
				return nil, ErrIncompatible
			}
			s, ok := v.(string)
			if !ok || !ConsoleToken(s, 64) {
				return nil, ErrIncompatible
			}
			defaults[k] = s
		}
	}
	items := []object{}
	if rawItems, present := doc["items"]; present && rawItems != nil {
		arr, ok := rawItems.([]any)
		if !ok {
			return nil, ErrIncompatible
		}
		if len(arr) > 64 {
			arr = arr[:64]
		}
		for _, entry := range arr {
			row, ok := entry.(object)
			if !ok {
				return nil, ErrIncompatible
			}
			providerID, ok := row["provider_id"].(string)
			if !ok || !ConsoleToken(providerID, 64) {
				return nil, ErrIncompatible
			}
			driverID, ok := managerOptToken(row, "driver_id", 64)
			if !ok {
				return nil, ErrIncompatible
			}
			transportID, ok := managerOptToken(row, "transport_id", 64)
			if !ok {
				return nil, ErrIncompatible
			}
			minVersion, ok := managerOptText(row, "minimum_version", 128)
			if !ok {
				return nil, ErrIncompatible
			}
			enabled, ok := row["enabled"].(bool)
			if !ok {
				return nil, ErrIncompatible
			}
			state, ok := row["state"].(string)
			if !ok || !ConsoleToken(state, 64) {
				return nil, ErrIncompatible
			}
			reason, ok := managerOptText(row, "reason", 512)
			if !ok {
				return nil, ErrIncompatible
			}
			// Real provider CLI versions include spaces/parens (e.g. "2.1.356 (Claude Code)").
			version, ok := managerOptText(row, "version", 256)
			if !ok {
				return nil, ErrIncompatible
			}
			authMode, ok := managerOptToken(row, "authentication_mode", 64)
			if !ok {
				return nil, ErrIncompatible
			}
			approvals, ok := managerStringList(row["approvals"], func(s string) bool { return ConsoleToken(s, 64) }, 32)
			if !ok {
				return nil, ErrIncompatible
			}
			standingAgy, ok := managerOptBool(row, "standing_agy_applied")
			if !ok {
				return nil, ErrIncompatible
			}
			webSearchPresent, ok := managerOptBool(row, "web_search_present")
			if !ok {
				return nil, ErrIncompatible
			}
			workspaceFileDeletion, ok := managerOptBool(row, "workspace_file_deletion")
			if !ok {
				return nil, ErrIncompatible
			}
			projected := object{
				"provider_id":         providerID,
				"driver_id":           driverID,
				"transport_id":        transportID,
				"minimum_version":     minVersion,
				"enabled":             enabled,
				"state":               state,
				"authentication_mode": authMode,
				"approvals":           approvals,
			}
			if reason != "" {
				projected["reason"] = reason
			}
			if version != "" {
				projected["version"] = version
			}
			if standingAgy != nil {
				projected["standing_agy_applied"] = *standingAgy
			}
			if webSearchPresent != nil {
				projected["web_search_present"] = *webSearchPresent
			}
			if workspaceFileDeletion != nil {
				projected["workspace_file_deletion"] = *workspaceFileDeletion
			}
			items = append(items, projected)
		}
	}
	return rawJSON(object{
		"ai_enabled":          aiEnabled,
		"config_revision":     configRev,
		"dolgorae_configured": dolgoraeConfigured,
		"dolgorae_ready":      dolgoraeReady,
		"defaults":            defaults,
		"items":               items,
	}), nil
}

// ProjectHaeryongManagerPersonas projects GET /api/v1/manager/personas into a closed DTO.
func ProjectHaeryongManagerPersonas(doc map[string]any) (json.RawMessage, error) {
	configRev, ok := managerNumber(doc["config_revision"])
	if !ok {
		return nil, ErrIncompatible
	}
	var defaultPersona any
	if rawDef, present := doc["default_persona_id"]; present && rawDef != nil {
		s, ok := rawDef.(string)
		if !ok || !ManagerPersonaID(s) {
			return nil, ErrIncompatible
		}
		defaultPersona = s
	}
	items := object{}
	if rawItems, present := doc["items"]; present && rawItems != nil {
		im, ok := rawItems.(object)
		if !ok {
			return nil, ErrIncompatible
		}
		count := 0
		for id, entry := range im {
			if count >= 256 {
				break
			}
			if !ManagerPersonaID(id) {
				return nil, ErrIncompatible
			}
			p, ok := entry.(object)
			if !ok {
				return nil, ErrIncompatible
			}
			rawName, ok1 := p["name"].(string)
			rawInstr, ok2 := p["instructions"].(string)
			if !ok1 || !ok2 {
				return nil, ErrIncompatible
			}
			name, ok1 := SanitizeManagerText(rawName, 256)
			instr, ok2 := SanitizeManagerText(rawInstr, 32768)
			if !ok1 || !ok2 {
				return nil, ErrIncompatible
			}
			driver, ok := managerOptToken(p, "driver", 64)
			if !ok {
				return nil, ErrIncompatible
			}
			model, ok := managerOptText(p, "model", 256)
			if !ok {
				return nil, ErrIncompatible
			}
			effort, ok := managerOptText(p, "effort", 128)
			if !ok {
				return nil, ErrIncompatible
			}
			ws, ok := managerOptBool(p, "web_search")
			if !ok {
				return nil, ErrIncompatible
			}
			proj := object{"name": name, "instructions": instr}
			if driver != "" {
				proj["driver"] = driver
			}
			if model != "" {
				proj["model"] = model
			}
			if effort != "" {
				proj["effort"] = effort
			}
			if ws != nil {
				proj["web_search"] = *ws
			}
			items[id] = proj
			count++
		}
	}
	projects := object{}
	if rawProjects, present := doc["projects"]; present && rawProjects != nil {
		pm, ok := rawProjects.(object)
		if !ok {
			return nil, ErrIncompatible
		}
		count := 0
		for projID, entry := range pm {
			if count >= 512 {
				break
			}
			if !ConsoleUUID(projID) {
				return nil, ErrIncompatible
			}
			pc, ok := entry.(object)
			if !ok {
				return nil, ErrIncompatible
			}
			ids, ok := managerStringList(pc["persona_ids"], ManagerPersonaID, 64)
			if !ok {
				return nil, ErrIncompatible
			}
			projEntry := object{"persona_ids": ids}
			if rawDef, present := pc["default_persona_id"]; present && rawDef != nil {
				s, ok := rawDef.(string)
				if !ok || !ManagerPersonaID(s) {
					return nil, ErrIncompatible
				}
				projEntry["default_persona_id"] = s
			} else {
				projEntry["default_persona_id"] = nil
			}
			projects[projID] = projEntry
			count++
		}
	}
	roleContracts := []object{}
	if rawContracts, present := doc["role_contracts"]; present && rawContracts != nil {
		arr, ok := rawContracts.([]any)
		if !ok {
			return nil, ErrIncompatible
		}
		if len(arr) > 16 {
			arr = arr[:16]
		}
		for _, entry := range arr {
			rc, ok := entry.(object)
			if !ok {
				return nil, ErrIncompatible
			}
			kind, ok1 := rc["session_kind"].(string)
			sum, ok2 := rc["sha256"].(string)
			size, ok3 := managerNumber(rc["byte_size"])
			if !ok1 || !ok2 || !ok3 || !ConsoleToken(kind, 64) || !ManagerSHA256(sum) {
				return nil, ErrIncompatible
			}
			roleContracts = append(roleContracts, object{
				"session_kind": kind,
				"sha256":       sum,
				"byte_size":    size,
			})
		}
	}
	return rawJSON(object{
		"config_revision":    configRev,
		"default_persona_id": defaultPersona,
		"items":              items,
		"projects":           projects,
		"role_contracts":     roleContracts,
	}), nil
}

// ProjectHaeryongManagerRuns projects GET /api/v1/manager/runs into a closed DTO.
func ProjectHaeryongManagerRuns(doc map[string]any) (json.RawMessage, error) {
	nextCursor, ok := managerCursor(doc)
	if !ok {
		return nil, ErrIncompatible
	}
	items := []object{}
	if rawItems, present := doc["items"]; present && rawItems != nil {
		arr, ok := rawItems.([]any)
		if !ok {
			return nil, ErrIncompatible
		}
		if len(arr) > 256 {
			arr = arr[:256]
		}
		for _, entry := range arr {
			row, ok := entry.(object)
			if !ok {
				return nil, ErrIncompatible
			}
			jobID, ok1 := row["job_id"].(string)
			scopeKind, ok2 := row["scope_kind"].(string)
			state, ok3 := row["state"].(string)
			createdAt, ok4 := managerReqTime(row, "created_at")
			updatedAt, ok5 := managerReqTime(row, "updated_at")
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ConsoleUUID(jobID) ||
				!ConsoleToken(scopeKind, 32) || !ConsoleToken(state, 64) {
				return nil, ErrIncompatible
			}
			projIDs, ok := managerStringList(row["project_ids"], ConsoleUUID, 128)
			if !ok {
				return nil, ErrIncompatible
			}
			attemptIDs, ok := managerStringList(row["attempt_ids"], ManagerAttemptID, 128)
			if !ok {
				return nil, ErrIncompatible
			}
			personaID, ok := managerOptToken(row, "persona_id", 64)
			if !ok || personaID != "" && !ManagerPersonaID(personaID) {
				return nil, ErrIncompatible
			}
			providerID, ok := managerOptToken(row, "provider_id", 64)
			if !ok {
				return nil, ErrIncompatible
			}
			webSearch, _ := row["web_search"].(bool)
			origin, ok := managerOptToken(row, "origin", 64)
			if !ok {
				return nil, ErrIncompatible
			}
			stage, ok := managerOptToken(row, "stage", 64)
			if !ok {
				return nil, ErrIncompatible
			}
			gatesPassed, ok := managerOptBool(row, "gates_passed")
			if !ok {
				return nil, ErrIncompatible
			}
			refusal, ok := managerOptText(row, "refusal_reason", 1024)
			if !ok {
				return nil, ErrIncompatible
			}
			proj := object{
				"job_id":      jobID,
				"scope_kind":  scopeKind,
				"project_ids": projIDs,
				"web_search":  webSearch,
				"state":       state,
				"attempt_ids": attemptIDs,
				"created_at":  createdAt,
				"updated_at":  updatedAt,
			}
			if personaID != "" {
				proj["persona_id"] = personaID
			}
			if providerID != "" {
				proj["provider_id"] = providerID
			}
			if origin != "" {
				proj["origin"] = origin
			}
			if stage != "" {
				proj["stage"] = stage
			}
			if gatesPassed != nil {
				proj["gates_passed"] = *gatesPassed
			}
			if refusal != "" {
				proj["refusal_reason"] = refusal
			}
			items = append(items, proj)
		}
	}
	return rawJSON(object{"items": items, "next_cursor": nextCursor}), nil
}

// ProjectHaeryongManagerRunAdmit projects POST /api/v1/manager/runs response
// (Haeryong returns HTTP 202 with {origin, config_revision, jobs}).
func ProjectHaeryongManagerRunAdmit(doc map[string]any) (json.RawMessage, error) {
	origin, ok1 := doc["origin"].(string)
	configRev, ok2 := managerNumber(doc["config_revision"])
	if !ok1 || !ok2 || !ConsoleToken(origin, 64) {
		return nil, ErrIncompatible
	}
	jobs := []object{}
	if rawJobs, present := doc["jobs"]; present && rawJobs != nil {
		arr, ok := rawJobs.([]any)
		if !ok {
			return nil, ErrIncompatible
		}
		if len(arr) > 128 {
			arr = arr[:128]
		}
		for _, entry := range arr {
			row, ok := entry.(object)
			if !ok {
				return nil, ErrIncompatible
			}
			jobID, ok1 := row["job_id"].(string)
			scopeKind, ok2 := row["scope_kind"].(string)
			state, ok3 := row["state"].(string)
			if !ok1 || !ok2 || !ok3 || !ConsoleUUID(jobID) || !ConsoleToken(scopeKind, 32) || !ConsoleToken(state, 64) {
				return nil, ErrIncompatible
			}
			projIDs, ok := managerStringList(row["project_ids"], ConsoleUUID, 128)
			if !ok {
				return nil, ErrIncompatible
			}
			projectID, ok := managerOptToken(row, "project_id", 64)
			if !ok || projectID != "" && !ConsoleUUID(projectID) {
				return nil, ErrIncompatible
			}
			personaID, ok := managerOptToken(row, "persona_id", 64)
			if !ok || personaID != "" && !ManagerPersonaID(personaID) {
				return nil, ErrIncompatible
			}
			providerID, ok := managerOptToken(row, "provider_id", 64)
			if !ok {
				return nil, ErrIncompatible
			}
			scopeHash, ok := managerOptToken(row, "scope_hash", 128)
			if !ok {
				return nil, ErrIncompatible
			}
			webSearch, _ := row["web_search"].(bool)
			coalesced, _ := row["coalesced"].(bool)
			proj := object{
				"job_id":      jobID,
				"scope_kind":  scopeKind,
				"project_ids": projIDs,
				"web_search":  webSearch,
				"state":       state,
				"coalesced":   coalesced,
				"scope_hash":  scopeHash,
			}
			if projectID != "" {
				proj["project_id"] = projectID
			}
			if personaID != "" {
				proj["persona_id"] = personaID
			}
			if providerID != "" {
				proj["provider_id"] = providerID
			}
			jobs = append(jobs, proj)
		}
	}
	return rawJSON(object{
		"origin":          origin,
		"config_revision": configRev,
		"jobs":            jobs,
	}), nil
}

func projectManagerAttemptFacts(raw any) (object, bool) {
	if raw == nil {
		return nil, true
	}
	m, ok := raw.(object)
	if !ok {
		return nil, false
	}
	out := object{}
	if id, present := m["attempt_id"]; present && id != nil {
		s, ok := id.(string)
		if !ok || s != "" && !ManagerAttemptID(s) {
			return nil, false
		}
		if s != "" {
			out["attempt_id"] = s
		}
	}
	for _, k := range []string{"web_search_recorded", "ended_without_output", "has_final_output"} {
		if b, ok := m[k].(bool); ok {
			out[k] = b
		}
	}
	return out, true
}

func projectBinaryIdentity(raw any) (object, bool) {
	if raw == nil {
		return nil, true
	}
	m, ok := raw.(object)
	if !ok {
		return nil, false
	}
	// Strip host filesystem `path` deliberately; retain only digest, version, and qualification bit.
	sha, ok := managerOptToken(m, "sha256", 128)
	if !ok {
		return nil, false
	}
	// Real daemon/driver binary versions include spaces (e.g. "dolgorae v0.2.0", "2.1.356 (Claude Code)").
	ver, ok := managerOptText(m, "version", 256)
	if !ok {
		return nil, false
	}
	qual, _ := m["qualified"].(bool)
	out := object{"qualified": qual}
	if sha != "" {
		out["sha256"] = sha
	}
	if ver != "" {
		out["version"] = ver
	}
	return out, true
}

func sanitizeAuditValue(v any, depth int) (any, bool) {
	if depth > 4 {
		return "[truncated]", true
	}
	switch x := v.(type) {
	case nil, bool, json.Number:
		return x, true
	case string:
		return SanitizeManagerText(x, 512)
	case []any:
		limit := min(len(x), 64)
		out := make([]any, 0, limit)
		for _, elem := range x[:limit] {
			s, ok := sanitizeAuditValue(elem, depth+1)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	case object:
		out := object{}
		count := 0
		for k, val := range x {
			if count >= 32 {
				break
			}
			if !ConsoleToken(k, 64) {
				return nil, false
			}
			if k == "path" || k == "binary_path" || k == "socket_path" {
				continue
			}
			s, ok := sanitizeAuditValue(val, depth+1)
			if !ok {
				return nil, false
			}
			out[k] = s
			count++
		}
		return out, true
	default:
		return nil, false
	}
}

func projectDolgoraeAudit(raw any) (object, bool) {
	if raw == nil {
		return nil, true
	}
	m, ok := raw.(object)
	if !ok {
		return nil, false
	}
	transportID, ok1 := managerOptToken(m, "transport_id", 64)
	driverID, ok2 := managerOptToken(m, "driver_id", 64)
	sessionKind, ok3 := managerOptToken(m, "session_kind", 64)
	// Real Dolgorae audit emits caller_ref like "aq:haeryong:attempt:<id>".
	callerRef, ok4 := managerOptCallerRef(m, "caller_ref")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return nil, false
	}
	daemonBin, ok := projectBinaryIdentity(m["daemon_binary"])
	if !ok {
		return nil, false
	}
	driverBin, ok := projectBinaryIdentity(m["driver_binary"])
	if !ok {
		return nil, false
	}
	instrName, ok := managerOptToken(m, "instruction_name", 128)
	if !ok {
		return nil, false
	}
	instrSHA, ok := managerOptToken(m, "instruction_sha256", 128)
	if !ok {
		return nil, false
	}
	gatesPassed, _ := m["gates_passed"].(bool)
	refusal, ok := managerOptText(m, "refusal_reason", 1024)
	if !ok {
		return nil, false
	}
	out := object{
		"transport_id": transportID,
		"driver_id":    driverID,
		"session_kind": sessionKind,
		"gates_passed": gatesPassed,
	}
	if callerRef != "" {
		out["caller_ref"] = callerRef
	}
	if daemonBin != nil {
		out["daemon_binary"] = daemonBin
	}
	if driverBin != nil {
		out["driver_binary"] = driverBin
	}
	if instrName != "" {
		out["instruction_name"] = instrName
	}
	if instrSHA != "" {
		out["instruction_sha256"] = instrSHA
	}
	if refusal != "" {
		out["refusal_reason"] = refusal
	}
	if rawSettings, present := m["effective_settings"]; present && rawSettings != nil {
		sm, ok := rawSettings.(object)
		if !ok {
			return nil, false
		}
		eff := object{}
		count := 0
		for k, v := range sm {
			if count >= 64 {
				break
			}
			if !ConsoleToken(k, 64) {
				return nil, false
			}
			entry, ok := v.(object)
			if !ok {
				return nil, false
			}
			ev, ok := managerOptToken(entry, "evidence", 64)
			if !ok {
				return nil, false
			}
			val, ok := sanitizeAuditValue(entry["value"], 0)
			if !ok {
				return nil, false
			}
			eff[k] = object{"value": val, "evidence": ev}
			count++
		}
		out["effective_settings"] = eff
	}
	if rawGates, present := m["gates"]; present && rawGates != nil {
		arr, ok := rawGates.([]any)
		if !ok {
			return nil, false
		}
		if len(arr) > 64 {
			arr = arr[:64]
		}
		gates := make([]object, 0, len(arr))
		for _, entry := range arr {
			g, ok := entry.(object)
			if !ok {
				return nil, false
			}
			gateName, ok1 := g["gate"].(string)
			outcome, ok2 := g["outcome"].(string)
			evidence, ok3 := managerOptToken(g, "evidence", 64)
			reason, ok4 := managerOptText(g, "reason", 512)
			val, ok5 := sanitizeAuditValue(g["value"], 0)
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ConsoleToken(gateName, 64) || !ConsoleToken(outcome, 64) {
				return nil, false
			}
			row := object{"gate": gateName, "outcome": outcome, "evidence": evidence}
			if val != nil {
				row["value"] = val
			}
			if reason != "" {
				row["reason"] = reason
			}
			gates = append(gates, row)
		}
		out["gates"] = gates
	}
	if ids, ok := managerStringList(m["delivered_mailbox_message_ids"], func(s string) bool { return ConsoleToken(s, 128) }, 128); !ok {
		return nil, false
	} else if len(ids) > 0 {
		out["delivered_mailbox_message_ids"] = ids
	}
	if ids, ok := managerStringList(m["collected_note_ids"], func(s string) bool { return ConsoleToken(s, 128) }, 128); !ok {
		return nil, false
	} else if len(ids) > 0 {
		out["collected_note_ids"] = ids
	}
	if b, ok := m["web_search_present"].(bool); ok && b {
		out["web_search_present"] = true
	}
	if rawWS, present := m["web_search_activity"]; present && rawWS != nil {
		ws, ok := rawWS.(object)
		if !ok {
			return nil, false
		}
		used, _ := ws["used"].(bool)
		note, ok := managerOptText(ws, "note", 512)
		if !ok {
			return nil, false
		}
		wsObj := object{"used": used}
		if note != "" {
			wsObj["note"] = note
		}
		if rawQ, present := ws["queries"]; present && rawQ != nil {
			arr, ok := rawQ.([]any)
			if !ok {
				return nil, false
			}
			if len(arr) > 64 {
				arr = arr[:64]
			}
			queries := make([]string, 0, len(arr))
			for _, item := range arr {
				s, ok := item.(string)
				if !ok {
					return nil, false
				}
				safe, ok := SanitizeManagerText(s, 512)
				if !ok {
					return nil, false
				}
				queries = append(queries, safe)
			}
			wsObj["queries"] = queries
		}
		if rawU, present := ws["urls"]; present && rawU != nil {
			arr, ok := rawU.([]any)
			if !ok {
				return nil, false
			}
			if len(arr) > 64 {
				arr = arr[:64]
			}
			urls := make([]string, 0, len(arr))
			for _, item := range arr {
				s, ok := item.(string)
				if !ok {
					return nil, false
				}
				safeURL, ok := sanitizeWebSearchURL(s)
				if !ok {
					continue
				}
				urls = append(urls, safeURL)
			}
			wsObj["urls"] = urls
		}
		out["web_search_activity"] = wsObj
	}
	if paths, ok := managerStringList(m["changed_paths"], LibraryPage, 256); !ok {
		return nil, false
	} else if len(paths) > 0 {
		out["changed_paths"] = paths
	}
	if paths, ok := managerStringList(m["removed_paths"], LibraryPage, 256); !ok {
		return nil, false
	} else if len(paths) > 0 {
		out["removed_paths"] = paths
	}
	if draftID, ok := managerOptToken(m, "draft_id", 64); !ok {
		return nil, false
	} else if draftID != "" {
		out["draft_id"] = draftID
	}
	if captureErr, ok := managerOptText(m, "workspace_capture_error", 1024); !ok {
		return nil, false
	} else if captureErr != "" {
		out["workspace_capture_error"] = captureErr
	}
	if b, ok := m["denial_follow_up"].(bool); ok && b {
		out["denial_follow_up"] = true
	}
	if b, ok := m["denial_no_output"].(bool); ok && b {
		out["denial_no_output"] = true
	}
	if turnID, ok := managerOptToken(m, "follow_up_turn_id", 128); !ok {
		return nil, false
	} else if turnID != "" {
		out["follow_up_turn_id"] = turnID
	}
	if code, ok := managerOptText(m, "native_error_code", 256); !ok {
		return nil, false
	} else if code != "" {
		out["native_error_code"] = code
	}
	if rawExit, present := m["exit_proof"]; present && rawExit != nil {
		ep, ok := rawExit.(object)
		if !ok {
			return nil, false
		}
		leaderExit, _ := ep["leader_exit"].(bool)
		leaderKind, ok1 := managerOptToken(ep, "leader_exit_kind", 64)
		pgidEmpty, ok2 := managerOptToken(ep, "pgid_empty", 32)
		captureAllowed, _ := ep["workspace_capture_allowed"].(bool)
		reason, ok3 := managerOptText(ep, "reason", 512)
		if !ok1 || !ok2 || !ok3 {
			return nil, false
		}
		exitObj := object{
			"leader_exit":               leaderExit,
			"pgid_empty":                pgidEmpty,
			"workspace_capture_allowed": captureAllowed,
		}
		if leaderKind != "" {
			exitObj["leader_exit_kind"] = leaderKind
		}
		if reason != "" {
			exitObj["reason"] = reason
		}
		out["exit_proof"] = exitObj
	}
	if rawPurge, present := m["purge"]; present && rawPurge != nil {
		pg, ok := rawPurge.(object)
		if !ok {
			return nil, false
		}
		attempted, _ := pg["attempted"].(bool)
		confirmed, _ := pg["confirmed"].(bool)
		purgedAt, ok1 := managerOptTime(pg, "purged_at")
		purgeErr, ok2 := managerOptText(pg, "error", 512)
		if !ok1 || !ok2 {
			return nil, false
		}
		purgeObj := object{"attempted": attempted, "confirmed": confirmed}
		if purgedAt != nil {
			purgeObj["purged_at"] = *purgedAt
		}
		if purgeErr != "" {
			purgeObj["error"] = purgeErr
		}
		out["purge"] = purgeObj
	}
	return out, true
}

// ProjectHaeryongManagerAttemptAudit projects GET /api/v1/manager/attempts/{id}/audit.
func ProjectHaeryongManagerAttemptAudit(doc map[string]any, targetAttemptID string) (json.RawMessage, error) {
	attemptID, ok1 := doc["attempt_id"].(string)
	jobID, ok2 := doc["job_id"].(string)
	state, ok3 := doc["state"].(string)
	if !ok1 || !ok2 || !ok3 || attemptID != targetAttemptID || !ManagerAttemptID(attemptID) ||
		!ConsoleUUID(jobID) || !ConsoleToken(state, 64) {
		return nil, ErrIncompatible
	}
	providerID, ok1 := managerOptToken(doc, "provider_id", 64)
	personaID, ok2 := managerOptToken(doc, "persona_id", 64)
	reason, ok3 := managerOptText(doc, "reason", 1024)
	reqID, ok4 := managerOptToken(doc, "provider_request_id", 128)
	sessID, ok5 := managerOptToken(doc, "provider_session_id", 128)
	approvals, ok6 := managerStringList(doc["active_approvals"], func(s string) bool { return ConsoleToken(s, 64) }, 32)
	facts, ok7 := projectManagerAttemptFacts(doc["attempt_facts"])
	dolgorae, ok8 := projectDolgoraeAudit(doc["dolgorae"])
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 || !ok8 || (personaID != "" && !ManagerPersonaID(personaID)) {
		return nil, ErrIncompatible
	}
	webSearch, _ := doc["web_search"].(bool)
	out := object{
		"attempt_id":       attemptID,
		"job_id":           jobID,
		"web_search":       webSearch,
		"state":            state,
		"active_approvals": approvals,
	}
	if providerID != "" {
		out["provider_id"] = providerID
	}
	if personaID != "" {
		out["persona_id"] = personaID
	}
	if reason != "" {
		out["reason"] = reason
	}
	if reqID != "" {
		out["provider_request_id"] = reqID
	}
	if sessID != "" {
		out["provider_session_id"] = sessID
	}
	if facts != nil {
		out["attempt_facts"] = facts
	}
	if dolgorae != nil {
		out["dolgorae"] = dolgorae
	}
	return rawJSON(out), nil
}

func projectManagerProposalItem(row object) (object, bool) {
	findingID, ok1 := row["finding_id"].(string)
	jobID, ok2 := row["job_id"].(string)
	kind, ok3 := row["kind"].(string)
	status, ok4 := row["status"].(string)
	projectID, ok5 := row["project_id"].(string)
	revision, ok6 := managerNumber(row["revision"])
	etag, ok7 := row["etag"].(string)
	createdAt, ok8 := managerReqTime(row, "created_at")
	updatedAt, ok9 := managerReqTime(row, "updated_at")
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 || !ok8 || !ok9 ||
		!ConsoleUUID(findingID) || !ConsoleUUID(jobID) || !ConsoleToken(kind, 64) ||
		!ConsoleToken(status, 64) || !ConsoleUUID(projectID) || !ConsoleETag(etag) {
		return nil, false
	}
	approvalReq, _ := row["approval_required"].(bool)
	reason, ok1 := managerOptText(row, "reason", 1024)
	heldReason, ok2 := managerOptText(row, "held_reason", 1024)
	rationale, ok3 := managerOptText(row, "rationale", 8192)
	uncertainty, ok4 := managerOptText(row, "uncertainty", 2048)
	docID, ok5 := managerOptUUID(row, "document_id")
	verID, ok6 := managerOptUUID(row, "version_id")
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
		return nil, false
	}
	var pagePath any
	if rawPage, present := row["page_path"]; present && rawPage != nil {
		s, ok := rawPage.(string)
		if !ok || !LibraryPage(s) {
			return nil, false
		}
		pagePath = s
	}
	attemptID, ok := managerOptToken(row, "attempt_id", 128)
	if !ok || (attemptID != "" && !ManagerAttemptID(attemptID)) {
		return nil, false
	}
	webSearch, _ := row["web_search_recorded"].(bool)
	noOutput, _ := row["ended_without_output"].(bool)
	decidedBy, ok1 := managerOptToken(row, "decided_by", 128)
	decidedAt, ok2 := managerOptTime(row, "decided_at")
	if !ok1 || !ok2 {
		return nil, false
	}
	out := object{
		"finding_id":        findingID,
		"job_id":            jobID,
		"kind":              kind,
		"status":            status,
		"approval_required": approvalReq,
		"rationale":         rationale,
		"project_id":        projectID,
		"document_id":       docID,
		"version_id":        verID,
		"revision":          revision,
		"etag":              etag,
		"created_at":        createdAt,
		"updated_at":        updatedAt,
	}
	if reason != "" {
		out["reason"] = reason
	}
	if heldReason != "" {
		out["held_reason"] = heldReason
	}
	if uncertainty != "" {
		out["uncertainty"] = uncertainty
	}
	if pagePath != nil {
		out["page_path"] = pagePath
	}
	if attemptID != "" {
		out["attempt_id"] = attemptID
	}
	if webSearch {
		out["web_search_recorded"] = true
	}
	if noOutput {
		out["ended_without_output"] = true
	}
	if decidedBy != "" {
		out["decided_by"] = decidedBy
	}
	if decidedAt != nil {
		out["decided_at"] = *decidedAt
	}
	if rawCorr, present := row["correction"]; present && rawCorr != nil {
		cm, ok := rawCorr.(object)
		if !ok {
			return nil, false
		}
		pp, ok1 := cm["page_path"].(string)
		before, ok2 := managerOptText(cm, "before_text", 32768)
		after, ok3 := managerOptText(cm, "after_text", 32768)
		targetVer, ok4 := cm["target_version_id"].(string)
		baseCurrent, _ := cm["base_is_current"].(bool)
		if !ok1 || !ok2 || !ok3 || !ok4 || !LibraryPage(pp) || !ConsoleUUID(targetVer) {
			return nil, false
		}
		out["correction"] = object{
			"page_path":         pp,
			"before_text":       before,
			"after_text":        after,
			"target_version_id": targetVer,
			"base_is_current":   baseCurrent,
		}
	}
	if rawLife, present := row["lifecycle"]; present && rawLife != nil {
		lm, ok := rawLife.(object)
		if !ok {
			return nil, false
		}
		op, ok1 := lm["operation"].(string)
		reasonClass, ok2 := lm["reason_class"].(string)
		currLife, ok3 := lm["current_lifecycle"].(string)
		expRev, ok4 := managerNumber(lm["expected_revision"])
		digest, ok5 := lm["impact_digest"].(string)
		affRefs, ok6 := managerNumber(lm["affected_references"])
		replDoc, ok7 := managerOptUUID(lm, "replacing_document_id")
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 ||
			!ConsoleToken(op, 32) || !ConsoleToken(reasonClass, 64) ||
			!ConsoleToken(currLife, 32) || (digest != "" && !ManagerSHA256(digest)) {
			return nil, false
		}
		impact := object{}
		if rawImp, present := lm["impact"]; present && rawImp != nil {
			im, ok := rawImp.(object)
			if !ok {
				return nil, false
			}
			count := 0
			for k, v := range im {
				if count >= 64 {
					break
				}
				n, ok := managerNumber(v)
				if !ok || !ConsoleToken(k, 64) {
					return nil, false
				}
				impact[k] = n
				count++
			}
		}
		lifeObj := object{
			"operation":           op,
			"reason_class":        reasonClass,
			"current_lifecycle":   currLife,
			"expected_revision":   expRev,
			"impact_digest":       digest,
			"impact":              impact,
			"affected_references": affRefs,
		}
		if replDoc != nil {
			lifeObj["replacing_document_id"] = *replDoc
		}
		out["lifecycle"] = lifeObj
	}
	return out, true
}

// ProjectHaeryongManagerProposals projects GET /api/v1/manager/proposals.
func ProjectHaeryongManagerProposals(doc map[string]any) (json.RawMessage, error) {
	nextCursor, ok := managerCursor(doc)
	if !ok {
		return nil, ErrIncompatible
	}
	items := []object{}
	if rawItems, present := doc["items"]; present && rawItems != nil {
		arr, ok := rawItems.([]any)
		if !ok {
			return nil, ErrIncompatible
		}
		if len(arr) > 256 {
			arr = arr[:256]
		}
		for _, entry := range arr {
			row, ok := entry.(object)
			if !ok {
				return nil, ErrIncompatible
			}
			proj, ok := projectManagerProposalItem(row)
			if !ok {
				return nil, ErrIncompatible
			}
			items = append(items, proj)
		}
	}
	return rawJSON(object{"items": items, "next_cursor": nextCursor}), nil
}

// ProjectHaeryongManagerProposal projects GET /api/v1/manager/proposals/{id}.
func ProjectHaeryongManagerProposal(doc map[string]any, targetFindingID string) (json.RawMessage, error) {
	proj, ok := projectManagerProposalItem(doc)
	if !ok || proj["finding_id"] != targetFindingID {
		return nil, ErrIncompatible
	}
	return rawJSON(proj), nil
}

// ProjectHaeryongManagerApproval projects POST /api/v1/manager/proposals/{id}/approve.
func ProjectHaeryongManagerApproval(doc map[string]any, targetFindingID string) (json.RawMessage, error) {
	findingID, ok := doc["finding_id"].(string)
	if !ok || findingID != targetFindingID || !ConsoleUUID(findingID) {
		return nil, ErrIncompatible
	}
	// Case 1: text correction materialized as draft (`ManagerCorrectionResult`)
	if draftID, ok := doc["draft_id"].(string); ok && draftID != "" {
		baseVer, ok1 := doc["base_version_id"].(string)
		propVer, ok2 := managerOptToken(doc, "proposed_version_id", 64)
		pagePath, ok3 := doc["page_path"].(string)
		payloadSHA, ok4 := managerOptToken(doc, "payload_sha256", 128)
		if !ok1 || !ok2 || !ok3 || !ok4 || !ConsoleUUID(draftID) || !ConsoleUUID(baseVer) || !LibraryPage(pagePath) {
			return nil, ErrIncompatible
		}
		out := object{
			"kind":            "text_correction",
			"finding_id":      findingID,
			"draft_id":        draftID,
			"base_version_id": baseVer,
			"page_path":       pagePath,
		}
		if propVer != "" {
			out["proposed_version_id"] = propVer
		}
		if payloadSHA != "" {
			out["payload_sha256"] = payloadSHA
		}
		return rawJSON(out), nil
	}
	// Case 2: lifecycle approval (`ManagerLifecycleApprovalResult`)
	status, ok := doc["status"].(string)
	if !ok || !ConsoleToken(status, 64) {
		return nil, ErrIncompatible
	}
	out := object{
		"kind":       "lifecycle",
		"finding_id": findingID,
		"status":     status,
	}
	if rawRes, present := doc["result"]; present && rawRes != nil {
		rm, ok := rawRes.(object)
		if !ok {
			return nil, ErrIncompatible
		}
		resObj := object{}
		if planID, ok := managerOptUUID(rm, "plan_id"); ok && planID != nil {
			resObj["plan_id"] = *planID
		}
		if docID, ok := managerOptUUID(rm, "document_id"); ok && docID != nil {
			resObj["document_id"] = *docID
		}
		if life, ok := managerOptToken(rm, "lifecycle", 32); ok && life != "" {
			resObj["lifecycle"] = life
		}
		if prev, ok := managerOptToken(rm, "previous_lifecycle", 32); ok && prev != "" {
			resObj["previous_lifecycle"] = prev
		}
		if rev, ok := managerNumber(rm["revision"]); ok {
			resObj["revision"] = rev
		}
		if changed, ok := rm["changed"].(bool); ok {
			resObj["changed"] = changed
		}
		if jobID, ok := managerOptUUID(rm, "job_id"); ok && jobID != nil {
			resObj["job_id"] = *jobID
		}
		out["result"] = resObj
	}
	return rawJSON(out), nil
}

func projectManagerNoteTargets(scopeKind string, raw any) ([]string, bool) {
	return managerStringList(raw, func(s string) bool {
		if scopeKind == "topic" {
			return ManagerTopicSlug(s)
		}
		return ConsoleUUID(s) || ConsoleToken(s, 128)
	}, 128)
}

// ProjectHaeryongManagerNotes projects GET /api/v1/manager/notes.
func ProjectHaeryongManagerNotes(doc map[string]any) (json.RawMessage, error) {
	nextCursor, ok := managerCursor(doc)
	if !ok {
		return nil, ErrIncompatible
	}
	items := []object{}
	if rawItems, present := doc["items"]; present && rawItems != nil {
		arr, ok := rawItems.([]any)
		if !ok {
			return nil, ErrIncompatible
		}
		if len(arr) > 256 {
			arr = arr[:256]
		}
		for _, entry := range arr {
			row, ok := entry.(object)
			if !ok {
				return nil, ErrIncompatible
			}
			noteID, ok1 := row["note_id"].(string)
			scopeKind, ok2 := row["scope_kind"].(string)
			rawKind, ok3 := row["kind"].(string)
			bodyBytes, ok4 := managerNumber(row["body_bytes"])
			originAttempt, ok5 := row["origin_attempt_id"].(string)
			createdAt, ok6 := managerReqTime(row, "created_at")
			expiresAt, ok7 := managerOptTime(row, "expires_at")
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 ||
				!ConsoleToken(noteID, 128) || !ConsoleToken(scopeKind, 32) ||
				!ManagerAttemptID(originAttempt) {
				return nil, ErrIncompatible
			}
			// Real manager note `kind` holds agent mail subject free text (spaces, Korean, punctuation).
			kind, ok := SanitizeManagerText(rawKind, 256)
			if !ok || strings.TrimSpace(kind) == "" {
				return nil, ErrIncompatible
			}
			targets, ok := projectManagerNoteTargets(scopeKind, row["scope_targets"])
			if !ok {
				return nil, ErrIncompatible
			}
			expired, _ := row["expired"].(bool)
			items = append(items, object{
				"note_id":           noteID,
				"scope_kind":        scopeKind,
				"scope_targets":     targets,
				"kind":              kind,
				"body_bytes":        bodyBytes,
				"origin_attempt_id": originAttempt,
				"created_at":        createdAt,
				"expires_at":        expiresAt,
				"expired":           expired,
			})
		}
	}
	return rawJSON(object{"items": items, "next_cursor": nextCursor}), nil
}

// ProjectHaeryongManagerNote projects GET /api/v1/manager/notes/{id}.
func ProjectHaeryongManagerNote(doc map[string]any, targetNoteID string) (json.RawMessage, error) {
	noteID, ok1 := doc["note_id"].(string)
	scopeKind, ok2 := doc["scope_kind"].(string)
	rawKind, ok3 := doc["kind"].(string)
	rawBody, ok4 := doc["body"].(string)
	originAttempt, ok5 := doc["origin_attempt_id"].(string)
	createdAt, ok6 := managerReqTime(doc, "created_at")
	expiresAt, ok7 := managerOptTime(doc, "expires_at")
	deletedAt, ok8 := managerOptTime(doc, "deleted_at")
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 || !ok8 ||
		noteID != targetNoteID || !ConsoleToken(noteID, 128) ||
		!ConsoleToken(scopeKind, 32) || !ManagerAttemptID(originAttempt) {
		return nil, ErrIncompatible
	}
	kind, ok := SanitizeManagerText(rawKind, 256)
	if !ok || strings.TrimSpace(kind) == "" {
		return nil, ErrIncompatible
	}
	body, ok := SanitizeManagerText(rawBody, 65536)
	if !ok {
		return nil, ErrIncompatible
	}
	targets, ok := projectManagerNoteTargets(scopeKind, doc["scope_targets"])
	if !ok {
		return nil, ErrIncompatible
	}
	out := object{
		"note_id":           noteID,
		"scope_kind":        scopeKind,
		"scope_targets":     targets,
		"kind":              kind,
		"body":              body,
		"origin_attempt_id": originAttempt,
		"created_at":        createdAt,
		"expires_at":        expiresAt,
	}
	if deletedAt != nil {
		out["deleted_at"] = *deletedAt
	}
	return rawJSON(out), nil
}

// ProjectHaeryongManagerNoteDelete projects DELETE /api/v1/manager/notes/{id}.
func ProjectHaeryongManagerNoteDelete(doc map[string]any, targetNoteID string) (json.RawMessage, error) {
	noteID, ok1 := doc["note_id"].(string)
	deleted, ok2 := doc["deleted"].(bool)
	if !ok1 || !ok2 || noteID != targetNoteID || !deleted {
		return nil, ErrIncompatible
	}
	return rawJSON(object{"note_id": noteID, "deleted": true}), nil
}

// ProjectHaeryongManagerAccepted projects 202 Accepted receipts for async manager mutations.
func ProjectHaeryongManagerAccepted(doc map[string]any, operationID string) (json.RawMessage, error) {
	state, ok := doc["state"].(string)
	if !ok || doc["operation_id"] != operationID || !slices.Contains([]string{"accepted", "pending", "reconciling"}, state) {
		return nil, ErrIncompatible
	}
	return rawJSON(object{"operation_id": operationID, "state": state}), nil
}

// ProjectHaeryongManagerOutcome projects GET /api/v1/operations/{operation_id} for manager mutations.
func ProjectHaeryongManagerOutcome(doc map[string]any, operationID, parentOp, targetID string) (json.RawMessage, error) {
	state, ok := doc["state"].(string)
	if !ok || doc["operation_id"] != operationID ||
		!slices.Contains([]string{"accepted", "pending", "reconciling", "completed", "failed"}, state) {
		return nil, ErrIncompatible
	}
	out := object{"operation_id": operationID, "state": state}
	if origStatus, present := doc["original_status"]; present && origStatus != nil {
		num, ok := managerNumber(origStatus)
		if !ok {
			return nil, ErrIncompatible
		}
		out["original_status"] = num
	}
	if state == "completed" {
		if meta, ok := doc["result_metadata"].(object); ok {
			var projected json.RawMessage
			var err error
			switch parentOp {
			case "admit-manager-run":
				projected, err = ProjectHaeryongManagerRunAdmit(meta)
			case "approve-manager-proposal":
				projected, err = ProjectHaeryongManagerApproval(meta, targetID)
			}
			if err != nil {
				return nil, ErrIncompatible
			}
			if len(projected) > 0 {
				var parsed any
				if json.Unmarshal(projected, &parsed) == nil {
					out["result"] = parsed
				}
			}
		}
	}
	return rawJSON(out), nil
}
