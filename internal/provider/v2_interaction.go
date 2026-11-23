package provider

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

const MaximumInteractionResponse = 64 << 10

var privateCommandPath = regexp.MustCompile(`(?i)(^|[^a-z0-9_.-])\.dolgorae($|[^a-z0-9_.-])`)
var shellDisplayQuotes = strings.NewReplacer("'", "", `"`, "", `\`, "")

func privateInteractionPath(path string) bool {
	for segment := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		if strings.EqualFold(segment, ".dolgorae") {
			return true
		}
	}
	return false
}

func interactionPath(p *pb.PathProjection, root string) (string, error) {
	value, ok := p.GetValue().(*pb.PathProjection_Utf8Path)
	if !ok || value.Utf8Path == "" || len(value.Utf8Path) > 4096 || !utf8.ValidString(value.Utf8Path) || strings.ContainsAny(value.Utf8Path, "\x00\\") {
		return "", ErrInvalid
	}
	name := value.Utf8Path
	if privateInteractionPath(name) {
		return "", ErrInvalid
	}
	if filepath.IsAbs(name) {
		var err error
		name, err = filepath.Rel(root, name)
		if err != nil {
			return "", ErrInvalid
		}
	}
	name = filepath.Clean(name)
	if name == ".." || strings.HasPrefix(name, "../") {
		return "", ErrInvalid
	}
	return filepath.ToSlash(name), nil
}

func permissionLabel(value, root string) (string, error) {
	for _, prefix := range []string{"filesystem_read:", "filesystem_write:"} {
		if !strings.HasPrefix(value, prefix) {
			continue
		}
		path := strings.TrimPrefix(value, prefix)
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || privateInteractionPath(path) {
			return "", ErrInvalid
		}
		relative, err := filepath.Rel(root, path)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return "", ErrInvalid
		}
		display := prefix + "[workspace]"
		if relative != "." {
			display += "/" + filepath.ToSlash(relative)
		}
		return cardText(display, "", 4096)
	}
	display, err := cardText(value, root, 4096)
	if err != nil || display != value || strings.ContainsAny(value, "/~") {
		return "", ErrInvalid
	}
	return display, nil
}

func isCardTextDelimiter(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("\"'`=():,;<>[]{}|", r)
}

func isNonColonCardDelimiter(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("\"'`=(),;<>[]{}|", r)
}

func splitCardTokens(s string) []string {
	var out []string
	for _, chunk := range strings.FieldsFunc(s, isNonColonCardDelimiter) {
		for len(chunk) > 0 {
			lower := strings.ToLower(chunk)
			if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
				schemeEnd := strings.Index(chunk, "://") + 3
				if nextColon := strings.IndexByte(chunk[schemeEnd:], ':'); nextColon >= 0 {
					out = append(out, chunk[:schemeEnd+nextColon])
					chunk = chunk[schemeEnd+nextColon+1:]
					continue
				}
				out = append(out, chunk)
				break
			}
			if strings.HasPrefix(lower, "file://") {
				rest := chunk[len("file://"):]
				if rest != "" && !strings.HasPrefix(rest, "/") && !strings.HasPrefix(rest, "~") {
					if slash := strings.IndexByte(rest, '/'); slash >= 0 {
						rest = rest[slash:]
					}
				}
				chunk = rest
				continue
			}
			colon := strings.IndexByte(chunk, ':')
			if colon < 0 {
				out = append(out, chunk)
				break
			}
			if colon > 0 {
				out = append(out, chunk[:colon])
			}
			chunk = chunk[colon+1:]
		}
	}
	return out
}

func replaceWorkspaceRoot(s, root string) (string, error) {
	if root == "" || !strings.Contains(s, root) {
		return s, nil
	}
	var out strings.Builder
	out.Grow(len(s))
	rest := s
	for {
		idx := strings.Index(rest, root)
		if idx < 0 {
			out.WriteString(rest)
			return out.String(), nil
		}
		startOK := idx == 0
		if !startOK {
			prev, _ := utf8.DecodeLastRuneInString(rest[:idx])
			startOK = isCardTextDelimiter(prev)
		}
		after := rest[idx+len(root):]
		endOK := after == ""
		var next rune
		if !endOK {
			next, _ = utf8.DecodeRuneInString(after)
			endOK = next == '/' || isCardTextDelimiter(next)
		}
		if !startOK || !endOK {
			out.WriteString(rest[:idx+1])
			rest = rest[idx+1:]
			continue
		}
		if next == '/' {
			tailEnd := strings.IndexFunc(after, isCardTextDelimiter)
			if tailEnd < 0 {
				tailEnd = len(after)
			}
			tail := after[:tailEnd]
			if privateInteractionPath(tail) {
				return "", ErrInvalid
			}
			relative, err := filepath.Rel(root, root+tail)
			if err != nil || relative == ".." || strings.HasPrefix(relative, "../") {
				return "", ErrInvalid
			}
		}
		out.WriteString(rest[:idx])
		out.WriteString("[workspace]")
		rest = after
	}
}

func cardText(s, root string, limit int) (string, error) {
	if len(s) > limit || !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 ||
		privateCommandPath.MatchString(s) || privateCommandPath.MatchString(shellDisplayQuotes.Replace(s)) {
		return "", ErrInvalid
	}
	var err error
	s, err = replaceWorkspaceRoot(s, root)
	if err != nil {
		return "", err
	}
	check := strings.ReplaceAll(s, "[workspace]", "workspace")
	for _, token := range splitCardTokens(check) {
		if strings.HasPrefix(token, "/") || strings.HasPrefix(token, "~/") || (strings.HasPrefix(token, "~") && strings.ContainsRune(token, '/')) {
			return "", ErrInvalid
		}
	}
	return s, nil
}

func isHostRootSegment(seg string, hasChild bool) bool {
	switch seg {
	case "Users", "private", "etc", "var", "tmp", "proc", "sys", "dev", "root", "opt", "usr", "sbin", "lib", "lib64", "Volumes", "Library", "System", "Applications", "Cores", "Network":
		return true
	case "home", "bin", "run", "mnt", "media", "srv", "boot":
		return hasChild
	default:
		return false
	}
}

func splitDiffGitPaths(rest string) ([]string, bool) {
	var out []string
	i := 0
	for i < len(rest) {
		for i < len(rest) && (rest[i] == ' ' || rest[i] == '\t') {
			i++
		}
		if i >= len(rest) {
			break
		}
		if rest[i] == '"' {
			start := i
			i++
			closed := false
			for i < len(rest) {
				if rest[i] == '\\' {
					i += 2
					continue
				}
				if rest[i] == '"' {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed || (i < len(rest) && rest[i] != ' ' && rest[i] != '\t') {
				return nil, false
			}
			out = append(out, rest[start:i])
			continue
		}
		start := i
		for i < len(rest) && rest[i] != ' ' && rest[i] != '\t' {
			if rest[i] == '"' || rest[i] == '\'' || rest[i] == '\\' {
				return nil, false
			}
			i++
		}
		out = append(out, rest[start:i])
	}
	return out, len(out) >= 2
}

func validDiffHeaderPath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return false
	}
	if strings.HasPrefix(p, "\"") {
		unquoted, err := strconv.Unquote(p)
		if err != nil {
			return false
		}
		p = unquoted
	} else if strings.ContainsAny(p, "\"'\\") {
		return false
	}
	if p == "" || !utf8.ValidString(p) || strings.ContainsFunc(p, func(r rune) bool { return r < 32 || r == 127 }) ||
		strings.ContainsRune(p, '\\') || privateCommandPath.MatchString(p) {
		return false
	}
	if p == "/dev/null" || p == "[workspace]" {
		return true
	}
	if strings.HasPrefix(p, "[workspace]/") {
		rest := strings.TrimPrefix(p, "[workspace]/")
		if rest == "" || strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, "~") || privateInteractionPath(rest) {
			return false
		}
		cleaned := filepath.Clean(rest)
		return cleaned != ".." && !strings.HasPrefix(cleaned, "../")
	}
	p = strings.TrimPrefix(p, "a/")
	p = strings.TrimPrefix(p, "b/")
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || privateInteractionPath(p) {
		return false
	}
	cleaned := filepath.Clean(p)
	return cleaned != ".." && !strings.HasPrefix(cleaned, "../")
}

func parseUnifiedHunkHeader(line string) (oldCount, newCount int, hasCounts bool) {
	if !strings.HasPrefix(line, "@@ -") {
		return 0, 0, false
	}
	rest := line[len("@@ -"):]
	oldSpec, afterOld, ok := strings.Cut(rest, " +")
	if !ok {
		return 0, 0, false
	}
	newSpec, _, ok := strings.Cut(afterOld, " @@")
	if !ok {
		return 0, 0, false
	}
	parseCount := func(spec string) (int, bool) {
		startStr, countStr, hasComma := strings.Cut(spec, ",")
		if startStr == "" {
			return 0, false
		}
		if _, err := strconv.Atoi(startStr); err != nil {
			return 0, false
		}
		if !hasComma {
			return 1, true
		}
		n, err := strconv.Atoi(countStr)
		if err != nil || n < 0 {
			return 0, false
		}
		return n, true
	}
	oldCount, ok1 := parseCount(oldSpec)
	newCount, ok2 := parseCount(newSpec)
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	return oldCount, newCount, true
}

func fileChangeDiffText(s, root string, limit int) (string, error) {
	if len(s) > limit || !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 ||
		privateCommandPath.MatchString(s) || privateCommandPath.MatchString(shellDisplayQuotes.Replace(s)) {
		return "", ErrInvalid
	}
	var err error
	s, err = replaceWorkspaceRoot(s, root)
	if err != nil {
		return "", err
	}
	parentRoot := ""
	if root != "" {
		if dir := filepath.Dir(root); dir != "/" && dir != "." {
			parentRoot = dir
		}
	}
	inHunk := false
	hasCounts := false
	oldRem, newRem := 0, 0
	for _, rawLine := range strings.Split(s, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		switch {
		case strings.HasPrefix(line, "@@ "):
			oldRem, newRem, hasCounts = parseUnifiedHunkHeader(line)
			inHunk = !hasCounts || oldRem > 0 || newRem > 0
			continue
		case strings.HasPrefix(line, "diff --git "):
			inHunk, hasCounts, oldRem, newRem = false, false, 0, 0
			fields, ok := splitDiffGitPaths(line[len("diff --git "):])
			if !ok {
				return "", ErrInvalid
			}
			for _, f := range fields {
				if !validDiffHeaderPath(f) {
					return "", ErrInvalid
				}
			}
			continue
		case strings.HasPrefix(line, "rename from ") || strings.HasPrefix(line, "rename to ") ||
			strings.HasPrefix(line, "copy from ") || strings.HasPrefix(line, "copy to "):
			inHunk, hasCounts, oldRem, newRem = false, false, 0, 0
			_, p, _ := strings.Cut(line, " ")
			_, p, _ = strings.Cut(p, " ")
			if !validDiffHeaderPath(p) {
				return "", ErrInvalid
			}
			continue
		case !inHunk && (strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ")):
			headerPath := line[4:]
			if tab := strings.IndexByte(headerPath, '\t'); tab >= 0 {
				headerPath = headerPath[:tab]
			}
			if !validDiffHeaderPath(headerPath) {
				return "", ErrInvalid
			}
			continue
		}
		if inHunk {
			if strings.HasPrefix(line, "\\ ") {
				continue
			}
			if hasCounts {
				switch {
				case line == "" || line[0] == ' ':
					if oldRem > 0 {
						oldRem--
					}
					if newRem > 0 {
						newRem--
					}
				case line[0] == '-':
					if oldRem > 0 {
						oldRem--
					}
				case line[0] == '+':
					if newRem > 0 {
						newRem--
					}
				default:
					inHunk, hasCounts, oldRem, newRem = false, false, 0, 0
				}
				if hasCounts && oldRem == 0 && newRem == 0 {
					inHunk, hasCounts = false, false
				}
			} else if line != "" && line[0] != ' ' && line[0] != '-' && line[0] != '+' {
				inHunk = false
			}
		}
		body := line
		if len(body) > 0 && (body[0] == '+' || body[0] == '-' || body[0] == ' ') {
			body = body[1:]
		}
		bodyCheck := strings.ReplaceAll(body, "[workspace]", "workspace")
		for _, tok := range splitCardTokens(bodyCheck) {
			lower := strings.ToLower(tok)
			if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
				continue
			}
			if strings.HasPrefix(tok, "~/") || (strings.HasPrefix(tok, "~") && strings.ContainsRune(tok, '/')) {
				return "", ErrInvalid
			}
			if !strings.HasPrefix(tok, "/") || tok == "/dev/null" {
				continue
			}
			if root != "" && strings.HasPrefix(tok, root) {
				return "", ErrInvalid
			}
			if parentRoot != "" && (tok == parentRoot || strings.HasPrefix(tok, parentRoot+"/")) {
				return "", ErrInvalid
			}
			seg, after, hasSlash := strings.Cut(tok[1:], "/")
			if isHostRootSegment(seg, hasSlash && after != "") {
				return "", ErrInvalid
			}
		}
	}
	return s, nil
}

func isAllowedShell(s string) bool {
	switch s {
	case "/bin/bash", "/bin/sh", "/bin/zsh", "bash", "sh", "zsh":
		return true
	default:
		return false
	}
}

func isShellCommandFlag(s string) bool {
	return s == "-c" || s == "-lc"
}

func safeRelativeOption(word string) bool {
	if !strings.HasPrefix(word, "-") || strings.ContainsRune(word, '~') {
		return false
	}
	idx := strings.Index(word, "./")
	if idx < 2 {
		return false
	}
	flag := word[1:idx]
	for _, r := range flag {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	rel := word[idx:]
	cleaned := filepath.Clean(rel)
	return !filepath.IsAbs(cleaned) && cleaned != ".." && !strings.HasPrefix(cleaned, "../")
}

func shellCommandCardText(command, root string, limit int) (string, error) {
	for _, separator := range []string{" -lc ", " -c "} {
		shell, script, wrapped := strings.Cut(command, separator)
		if !wrapped || !isAllowedShell(shell) {
			continue
		}
		if privateCommandPath.MatchString(shellDisplayQuotes.Replace(script)) {
			return "", ErrInvalid
		}
		prefix, suffix := shell+separator, ""
		if len(script) > 1 && (script[0] == '"' || script[0] == '\'') {
			delimiter := script[:1]
			if strings.HasSuffix(script, delimiter) && strings.Count(script, delimiter) == 2 &&
				(script[0] == '\'' || script[len(script)-2] != '\\') {
				// The wrapper's quotes surround the script, not its operands.
				prefix += delimiter
				suffix = delimiter
				script = script[1 : len(script)-1]
			} else {
				// The display string has no reliable outer quote boundary.
				root = ""
			}
		}
		safeScript, err := commandCardText(script, root, limit-len(prefix)-len(suffix))
		if err != nil {
			return "", err
		}
		return prefix + safeScript + suffix, nil
	}
	return commandCardText(command, root, limit)
}

func commandCardText(command, root string, limit int) (string, error) {
	return commandDisplayText(command, root, limit, false)
}

func commandDisplayText(command, root string, limit int, wholeArgument bool) (string, error) {
	if len(command) > limit || !utf8.ValidString(command) || strings.IndexByte(command, 0) >= 0 ||
		privateCommandPath.MatchString(command) || privateCommandPath.MatchString(shellDisplayQuotes.Replace(command)) {
		return "", ErrInvalid
	}
	// Keep the original display separators. Shell syntax, quoting and escaping
	// can all put a private absolute path next to an otherwise harmless word.
	const punctuation = "\"'`=()<>|&;:\\{}[],$*?!#"
	if wholeArgument && root != "" &&
		(command == root || strings.HasPrefix(command, root+"/")) {
		relative, err := filepath.Rel(root, command)
		if err != nil || relative == ".." || strings.HasPrefix(relative, "../") {
			return "", ErrInvalid
		}
		tail := command[len(root):]
		// The typed boundary fixes containment. Still refuse private path-like
		// fragments embedded in the public display text.
		if _, err := commandDisplayText("workspace"+tail, "", limit+len("workspace"), false); err != nil {
			return "", err
		}
		return "[workspace]" + tail, nil
	}
	rootNeedsQuotes := strings.ContainsFunc(root, unicode.IsSpace)
	boundary := func(r rune) bool {
		return unicode.IsSpace(r) || !strings.ContainsRune("._-~/", r) && (unicode.IsPunct(r) || unicode.IsSymbol(r))
	}
	var quote rune
	escaped := false
	pathEnds := func(rest string) bool {
		if rest == "" {
			return true
		}
		next, width := utf8.DecodeRuneInString(rest)
		if quote != 0 {
			if next != quote {
				return false
			}
			rest = rest[width:]
			if rest == "" {
				return true
			}
			next, _ = utf8.DecodeRuneInString(rest)
		}
		// A quoted fragment followed by another word may be part of the
		// same operand. Only an actual separator can terminate the path.
		return strings.ContainsRune(" \t\n<>|&;()", next)
	}
	var display strings.Builder
	for command != "" {
		start := strings.IndexFunc(command, func(r rune) bool { return !boundary(r) })
		if start < 0 {
			display.WriteString(command)
			break
		}
		display.WriteString(command[:start])
		for _, r := range command[:start] {
			switch {
			case escaped:
				escaped = false
			case r == '\\' && quote != '\'':
				escaped = true
			case r == quote:
				quote = 0
			case quote == 0 && (r == '\'' || r == '"'):
				quote = r
			}
		}
		command = command[start:]
		for _, scheme := range []string{"https://", "http://"} {
			if rest, ok := strings.CutPrefix(command, scheme); ok && rest != "" && rest[0] != '/' && strings.IndexFunc(rest, boundary) != 0 {
				display.WriteString(scheme)
				command = rest
				break
			}
		}
		// A root containing whitespace is one path only inside an operand's
		// quotes or at the beginning of a separate argument.
		if root != "" && !strings.ContainsAny(root, punctuation) && strings.HasPrefix(command, root) {
			tail := command[len(root):]
			end := strings.IndexFunc(tail, boundary)
			if end < 0 {
				end = len(tail)
			}
			if quote != 0 && strings.HasPrefix(tail, "/") {
				closeQuote := strings.IndexRune(tail, quote)
				if closeQuote < 0 || strings.ContainsAny(tail[:closeQuote], "\\$`") {
					return "", ErrInvalid
				}
				end = closeQuote
			}
			if end == 0 || tail[0] == '/' {
				if escaped || rootNeedsQuotes && quote == 0 || !pathEnds(tail[end:]) {
					return "", ErrInvalid
				}
				path := command[:len(root)+end]
				if wholeArgument && quote == 0 {
					// Whitespace does not end a separately supplied argv value.
					path = command
				}
				relative, err := filepath.Rel(root, path)
				if err != nil || relative == ".." || strings.HasPrefix(relative, "../") {
					return "", ErrInvalid
				}
				display.WriteString("[workspace]")
				display.WriteString(tail[:end])
				command = tail[end:]
				continue
			}
		}
		end := strings.IndexFunc(command, boundary)
		if end < 0 {
			end = len(command)
		}
		word := command[:end]
		if !escaped && word == "/dev/null" && pathEnds(command[end:]) {
			display.WriteString(word)
			command = command[end:]
			continue
		}
		// A slash attached to an option may start an absolute operand.
		if strings.HasPrefix(word, "/") || strings.HasPrefix(word, "~") ||
			strings.HasPrefix(word, "-") && strings.ContainsRune(word, '/') && !safeRelativeOption(word) {
			return "", ErrInvalid
		}
		display.WriteString(word)
		command = command[end:]
		escaped = false
	}
	return display.String(), nil
}

func cardQuestions(qs []*pb.InteractionQuestion, root string) ([]InteractionQuestionCard, bool, error) {
	if len(qs) == 0 || len(qs) > 64 {
		return nil, false, ErrInvalid
	}
	out := make([]InteractionQuestionCard, 0, len(qs))
	seen := map[string]bool{}
	secret := false
	for _, q := range qs {
		if q == nil || q.Id == "" || len(q.Id) > 256 || seen[q.Id] || q.Question == "" || len(q.GetOptions().GetItems()) > 256 {
			return nil, false, ErrInvalid
		}
		seen[q.Id] = true
		header, err := cardText(q.Header, root, 512)
		if err != nil {
			return nil, false, err
		}
		question, err := cardText(q.Question, root, 4096)
		if err != nil {
			return nil, false, err
		}
		c := InteractionQuestionCard{ID: q.Id, Header: header, Question: question, AllowsOther: q.AllowsOther, IsSecret: q.IsSecret}
		labels := map[string]bool{}
		for _, o := range q.GetOptions().GetItems() {
			if o == nil || o.Label == "" || labels[o.Label] {
				return nil, false, ErrInvalid
			}
			label, err := cardText(o.Label, root, 4096)
			if err != nil || label != o.Label {
				return nil, false, ErrInvalid
			}
			description, err := cardText(o.Description, root, 4096)
			if err != nil {
				return nil, false, err
			}
			labels[label] = true
			c.Options = append(c.Options, InteractionOptionCard{Label: label, Description: description})
		}
		out = append(out, c)
		secret = secret || q.IsSecret
	}
	return out, secret, nil
}

func interactionBounds(caps *pb.GetCapabilitiesResponse) (int, int, error) {
	c := caps.GetInteractions()
	if c == nil || !known(c.ProtoReflect()) || c.MaximumResponseBytes == 0 || c.MaximumSafePayloadBytes == 0 {
		return 0, 0, ErrInvalid
	}
	return min(int(c.MaximumSafePayloadBytes), MaximumReceive), min(int(c.MaximumResponseBytes), MaximumInteractionResponse), nil
}

func DecodeCardDetailV2(b Bound, run *pb.RunProjection, raw *pb.ControllerInteraction, caps *pb.GetCapabilitiesResponse) (CardDetail, error) {
	inputLimit, responseLimit, err := interactionBounds(caps)
	if err != nil || raw == nil || proto.Size(raw) > inputLimit || !known(raw.ProtoReflect()) {
		return CardDetail{}, ErrInvalid
	}
	snap, err := ProjectionFromRunV2(run, b)
	if err != nil {
		return CardDetail{}, err
	}
	s := raw.Summary
	if s == nil || s.InteractionId == "" || len(s.InteractionId) > 256 || s.RunId != b.Binding.RunID || s.StateRevision == 0 || s.ControllerKind != pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT ||
		raw.Stamp == nil || !proto.Equal(raw.Stamp, run.GetStamp()) || raw.Stamp.RunStateRevision != snap.Revision || raw.Stamp.CapturedHeadCursor != snap.Head || raw.Stamp.InteractionStateRevision < s.StateRevision ||
		s.CreatedAt == nil || s.CreatedAt.CheckValid() != nil {
		return CardDetail{}, ErrInvalid
	}
	displayTitle := cardText
	if s.Kind == pb.InteractionKind_INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL {
		displayTitle = commandCardText
	}
	title, err := displayTitle(s.SafeTitle, b.Workspace.CanonicalRoot, 512)
	if err != nil {
		return CardDetail{}, err
	}
	out := CardDetail{InteractionID: s.InteractionId, RunID: s.RunId, Title: title, ControllerKind: "interactive_client", RequiresUserEscalation: s.RequiresUserEscalation,
		ContainsProtectedInput: s.ContainsProtectedInput, CreatedAt: s.CreatedAt.AsTime(), InteractionRevision: raw.Stamp.InteractionStateRevision, ResponseSchemaID: raw.ResponseSchemaId,
		RunRevision: snap.Revision, WriterRevision: raw.Stamp.WriterStateRevision, HeadCursor: snap.Head, TurnID: snap.TurnID, ThreadGeneration: snap.ThreadGeneration,
		ControllerID: snap.ControllerID, ControllerGeneration: snap.ControllerGeneration, RecordCompatibility: snap.RecordCompatibility, MaximumResponseBytes: responseLimit}
	if s.ExpiresAt != nil {
		if s.ExpiresAt.CheckValid() != nil {
			return CardDetail{}, ErrInvalid
		}
		t := s.ExpiresAt.AsTime()
		out.ExpiresAt = &t
	}
	if s.ResolvedAt != nil {
		if s.ResolvedAt.CheckValid() != nil {
			return CardDetail{}, ErrInvalid
		}
		t := s.ResolvedAt.AsTime()
		out.ResolvedAt = &t
	}
	switch s.Status {
	case pb.InteractionStatus_INTERACTION_STATUS_PENDING:
		out.Status = "pending"
	case pb.InteractionStatus_INTERACTION_STATUS_RESOLVED:
		out.Status = "resolved"
		out.ResolutionState = "resolved_elsewhere"
	case pb.InteractionStatus_INTERACTION_STATUS_STALE:
		out.Status = "stale"
	default:
		return CardDetail{}, ErrInvalid
	}
	switch s.Kind {
	case pb.InteractionKind_INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL:
		out.Kind = "command"
	case pb.InteractionKind_INTERACTION_KIND_FILE_CHANGE_APPROVAL:
		out.Kind = "file"
	case pb.InteractionKind_INTERACTION_KIND_USER_INPUT:
		out.Kind = "input"
	case pb.InteractionKind_INTERACTION_KIND_PERMISSION_REQUEST:
		out.Kind = "permission"
	case pb.InteractionKind_INTERACTION_KIND_MCP_ELICITATION:
		out.Kind = "mcp"
	case pb.InteractionKind_INTERACTION_KIND_CONNECTOR_APPROVAL:
		out.Kind = "connector"
	case pb.InteractionKind_INTERACTION_KIND_UNSUPPORTED_REQUEST:
		out.Kind = "unsupported"
	default:
		return CardDetail{}, ErrInvalid
	}
	if s.ContainsProtectedInput && out.Kind != "input" && out.Kind != "mcp" && out.Kind != "permission" {
		return CardDetail{}, ErrInvalid
	}
	supported := false
	for _, item := range caps.GetInteractions().GetItems() {
		if item.GetKind() == s.Kind {
			supported = item.GetSupport() == pb.InteractionSupport_INTERACTION_SUPPORT_SUPPORTED
		}
	}
	if u := raw.GetUnsupported(); u != nil {
		if len(raw.Decisions) != 0 || raw.ResponseSchemaId != "dolgorae.interaction.unsupported/v1" {
			return CardDetail{}, ErrInvalid
		}
		out.Unsupported = &UnsupportedInteractionCard{OriginalKind: out.Kind, Reason: "unsupported"}
		return out, nil
	}
	// Connector is recognized by the pin; the fixed H3 normalized handler does not
	// accept it. A declaration alone must not create an approval capability.
	if out.Kind == "connector" {
		out.Unsupported = &UnsupportedInteractionCard{OriginalKind: out.Kind, Reason: "unsupported"}
		return out, nil
	}
	expectedSchema := ""
	switch v := raw.Payload.(type) {
	case *pb.ControllerInteraction_CommandApproval:
		if out.Kind != "command" || v.CommandApproval == nil {
			return CardDetail{}, ErrInvalid
		}
		expectedSchema = "dolgorae.interaction.command-approval/v1"
		c := v.CommandApproval
		if c.Title == "" || c.Message == "" || len(c.Command) == 0 || len(c.Command) > 256 {
			return CardDetail{}, ErrInvalid
		}
		cwd, err := interactionPath(c.Cwd, b.Workspace.CanonicalRoot)
		if err != nil || strings.HasPrefix(cwd, "~") {
			return CardDetail{}, ErrInvalid
		}
		title, err := commandCardText(c.Title, b.Workspace.CanonicalRoot, 512)
		if err != nil {
			return CardDetail{}, err
		}
		message, err := commandCardText(c.Message, b.Workspace.CanonicalRoot, 4096)
		if err != nil {
			return CardDetail{}, err
		}
		reason, err := commandCardText(c.GetReason(), b.Workspace.CanonicalRoot, 4096)
		if err != nil {
			return CardDetail{}, err
		}
		command := make([]string, len(c.Command))
		if len(c.Command) == 1 {
			command[0], err = shellCommandCardText(c.Command[0], b.Workspace.CanonicalRoot, 4096)
			if err != nil {
				return CardDetail{}, err
			}
		} else if len(c.Command) == 3 && isAllowedShell(c.Command[0]) && isShellCommandFlag(c.Command[1]) {
			command[0] = c.Command[0]
			command[1] = c.Command[1]
			command[2], err = commandCardText(c.Command[2], b.Workspace.CanonicalRoot, 4096)
			if err != nil {
				return CardDetail{}, err
			}
		} else {
			for i, arg := range c.Command {
				command[i], err = commandDisplayText(arg, b.Workspace.CanonicalRoot, 4096, true)
				if err != nil {
					return CardDetail{}, err
				}
			}
		}
		out.CommandApproval = &CommandApprovalCard{Title: title, Message: message, Reason: reason, WorkingDirectory: cwd, Command: command}
	case *pb.ControllerInteraction_FileChangeApproval:
		if out.Kind != "file" || v.FileChangeApproval == nil {
			return CardDetail{}, ErrInvalid
		}
		expectedSchema = "dolgorae.interaction.file-change-approval/v1"
		f := v.FileChangeApproval
		digest, e := hex.DecodeString(f.SnapshotSha256)
		if e != nil || len(digest) != 32 || f.SnapshotSha256 != strings.ToLower(f.SnapshotSha256) {
			return CardDetail{}, ErrInvalid
		}
		title, e := cardText(f.Title, b.Workspace.CanonicalRoot, 512)
		if e != nil || title == "" {
			return CardDetail{}, ErrInvalid
		}
		message, e := cardText(f.Message, b.Workspace.CanonicalRoot, 4096)
		if e != nil || message == "" {
			return CardDetail{}, ErrInvalid
		}
		reason, e := cardText(f.GetReason(), b.Workspace.CanonicalRoot, 4096)
		if e != nil {
			return CardDetail{}, e
		}
		c := &FileChangeApprovalCard{Title: title, Message: message, Reason: reason, SnapshotSHA256: f.SnapshotSha256, SnapshotRevision: f.SnapshotRevision}
		switch representation := f.Representation.(type) {
		case *pb.FileChangeApprovalInteraction_InlineChanges:
			changes := representation.InlineChanges.GetItems()
			if len(changes) == 0 || len(changes) > 4096 {
				return CardDetail{}, ErrInvalid
			}
			total := 0
			for _, change := range changes {
				if change == nil {
					return CardDetail{}, ErrInvalid
				}
				name, e := interactionPath(change.Path, b.Workspace.CanonicalRoot)
				if e != nil || name == "." {
					return CardDetail{}, ErrInvalid
				}
				kind := ""
				switch change.Kind {
				case pb.FileChangeKind_FILE_CHANGE_KIND_ADD:
					kind = "add"
				case pb.FileChangeKind_FILE_CHANGE_KIND_UPDATE:
					kind = "update"
				case pb.FileChangeKind_FILE_CHANGE_KIND_DELETE:
					kind = "delete"
				default:
					return CardDetail{}, ErrInvalid
				}
				move := ""
				if change.MovePath != nil {
					if kind != "update" {
						return CardDetail{}, ErrInvalid
					}
					move, e = interactionPath(change.MovePath, b.Workspace.CanonicalRoot)
					if e != nil || move == "." {
						return CardDetail{}, ErrInvalid
					}
				}
				total += len(change.UnifiedDiff)
				if total > 65536 {
					return CardDetail{}, ErrInvalid
				}
				diff, e := fileChangeDiffText(change.UnifiedDiff, b.Workspace.CanonicalRoot, 65536)
				if e != nil {
					return CardDetail{}, e
				}
				c.InlineChanges = append(c.InlineChanges, FileChangeItem{Path: name, MovePath: move, Kind: kind, UnifiedDiff: diff})
			}
		case *pb.FileChangeApprovalInteraction_ChangeArtifact:
			a := representation.ChangeArtifact
			if a == nil || a.Kind != pb.ArtifactKind_ARTIFACT_KIND_FILE_CHANGE_DIFF || a.Visibility != pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY ||
				a.MediaType != "text/x-diff" || a.ByteLength == 0 || a.ByteLength > MaximumOriginal || len(a.Sha256) != 64 {
				return CardDetail{}, ErrInvalid
			}
			c.ChangeArtifact = &Artifact{ID: a.ArtifactId, Kind: int32(a.Kind), Visibility: int32(a.Visibility), MediaType: a.MediaType, Length: a.ByteLength, SHA256: a.Sha256}
		default:
			return CardDetail{}, ErrInvalid
		}
		out.FileChangeApproval = c
	case *pb.ControllerInteraction_Permission:
		if out.Kind != "permission" || v.Permission == nil {
			return CardDetail{}, ErrInvalid
		}
		expectedSchema = "dolgorae.interaction.permission/v2"
		p := v.Permission
		title, e := cardText(p.Title, b.Workspace.CanonicalRoot, 512)
		if e != nil || title == "" {
			return CardDetail{}, ErrInvalid
		}
		reason, e := cardText(p.Reason, b.Workspace.CanonicalRoot, 4096)
		if e != nil {
			return CardDetail{}, e
		}
		if len(p.RequestedPermissions) == 0 || len(p.RequestedPermissions) > 256 {
			return CardDetail{}, ErrInvalid
		}
		seen := map[string]bool{}
		labels := []string{}
		grants := map[string]string{}
		for _, permission := range p.RequestedPermissions {
			display, e := permissionLabel(permission, b.Workspace.CanonicalRoot)
			if e != nil || display == "" || seen[display] {
				return CardDetail{}, ErrInvalid
			}
			seen[display] = true
			labels = append(labels, display)
			grants[display] = permission
		}
		out.Permission = &PermissionCard{Title: title, Reason: reason, RequestedPermissions: labels, nativeGrants: grants}
	case *pb.ControllerInteraction_UserInput:
		if out.Kind != "input" || v.UserInput == nil {
			return CardDetail{}, ErrInvalid
		}
		expectedSchema = "dolgorae.interaction.user-input/v1"
		questions, secret, e := cardQuestions(v.UserInput.Questions, b.Workspace.CanonicalRoot)
		if e != nil {
			return CardDetail{}, e
		}
		if secret != s.ContainsProtectedInput {
			return CardDetail{}, ErrInvalid
		}
		out.UserInput = &UserInputCard{IsBlocking: v.UserInput.IsBlocking, Questions: questions}
	case *pb.ControllerInteraction_McpElicitation:
		if out.Kind != "mcp" || v.McpElicitation == nil {
			return CardDetail{}, ErrInvalid
		}
		expectedSchema = "dolgorae.interaction.mcp-elicitation/v2"
		m := v.McpElicitation
		title, e := cardText(m.Title, b.Workspace.CanonicalRoot, 512)
		if e != nil || title == "" {
			return CardDetail{}, ErrInvalid
		}
		server, e := cardText(m.ServerName, b.Workspace.CanonicalRoot, 256)
		if e != nil || server == "" {
			return CardDetail{}, ErrInvalid
		}
		var questions []InteractionQuestionCard
		secret := false
		if len(m.Questions) > 0 {
			questions, secret, e = cardQuestions(m.Questions, b.Workspace.CanonicalRoot)
			if e != nil {
				return CardDetail{}, e
			}
		}
		if secret && !s.ContainsProtectedInput {
			return CardDetail{}, ErrInvalid
		}
		out.McpElicitation = &McpElicitationCard{Title: title, ServerName: server, PolicyOnly: len(m.Questions) == 0, Questions: questions}
	default:
		return CardDetail{}, ErrInvalid
	}
	if raw.ResponseSchemaId != expectedSchema {
		return CardDetail{}, ErrInvalid
	}
	seen := map[string]bool{}
	for _, decision := range raw.Decisions {
		name := ""
		switch decision {
		case pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE:
			name = "accept_once"
		case pb.InteractionDecision_INTERACTION_DECISION_DECLINE:
			name = "decline"
		case pb.InteractionDecision_INTERACTION_DECISION_CANCEL:
			name = "cancel"
		default:
			return CardDetail{}, ErrInvalid
		}
		if seen[name] || out.Kind == "input" || (out.McpElicitation != nil && out.McpElicitation.PolicyOnly && name == "accept_once") {
			return CardDetail{}, ErrInvalid
		}
		seen[name] = true
		out.Decisions = append(out.Decisions, name)
	}
	if out.Kind != "input" && len(out.Decisions) == 0 {
		return CardDetail{}, ErrInvalid
	}
	out.Supported = supported && out.Status == "pending" && !snap.Closed && run.RecordCompatibility == pb.RecordCompatibility_RECORD_COMPATIBILITY_MODERN
	if !out.Supported {
		out.Decisions = nil
	}
	return out, nil
}

func (p *V2Adapter) CardDetail(ctx context.Context, b Bound, id string) (CardDetail, error) {
	caps, err := p.Port.GetCapabilities(ctx, &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2})
	if err != nil {
		return CardDetail{}, err
	}
	run, err := p.Port.GetRun(ctx, &pb.GetRunRequest{Run: refV2(b)})
	if err != nil {
		return CardDetail{}, err
	}
	if run == nil || run.Run == nil || run.Run.Lifecycle == pb.RunLifecycle_RUN_LIFECYCLE_CLOSED {
		return CardDetail{}, ErrInvalid
	}
	pending, err := p.Port.ListPendingInteractions(ctx, &pb.ListPendingInteractionsRequest{Run: refV2(b)})
	if err != nil {
		return CardDetail{}, err
	}
	if pending == nil || !known(pending.ProtoReflect()) || len(pending.Items) > 256 {
		return CardDetail{}, ErrInvalid
	}
	if !proto.Equal(pending.Stamp, run.Run.Stamp) {
		return CardDetail{}, ErrSnapshotRace
	}
	response, err := p.Port.GetControllerInteraction(ctx, &pb.GetControllerInteractionRequest{Run: refV2(b), Controller: carrierV2(b), InteractionId: id})
	if err != nil {
		return CardDetail{}, err
	}
	if response == nil || response.Interaction == nil || response.Interaction.Summary.GetInteractionId() != id {
		return CardDetail{}, ErrInvalid
	}
	if response.Interaction.Stamp != nil && run.Run.Stamp != nil && !proto.Equal(response.Interaction.Stamp, run.Run.Stamp) {
		return CardDetail{}, ErrSnapshotRace
	}
	found := false
	seen := map[string]bool{}
	for _, item := range pending.Items {
		if item == nil || item.RunId != b.Binding.RunID || item.Status != pb.InteractionStatus_INTERACTION_STATUS_PENDING || seen[item.InteractionId] {
			return CardDetail{}, ErrInvalid
		}
		seen[item.InteractionId] = true
		if item.InteractionId == id {
			if !proto.Equal(item, response.Interaction.Summary) {
				return CardDetail{}, ErrSnapshotRace
			}
			found = true
		}
	}
	if found != (response.Interaction.Summary.GetStatus() == pb.InteractionStatus_INTERACTION_STATUS_PENDING) {
		return CardDetail{}, ErrSnapshotRace
	}
	out, err := DecodeCardDetailV2(b, run.Run, response.Interaction, caps)
	if err != nil {
		return CardDetail{}, err
	}
	if out.FileChangeApproval != nil && out.FileChangeApproval.ChangeArtifact != nil {
		a := *out.FileChangeApproval.ChangeArtifact
		data, err := p.ReadOriginal(ctx, b, a)
		if err != nil {
			return CardDetail{}, err
		}
		defer clear(data)
		out.FileChangeApproval.VerifiedDiff, err = fileChangeDiffText(string(data), b.Workspace.CanonicalRoot, MaximumOriginal)
		if err != nil {
			return CardDetail{}, err
		}
	}
	return out, nil
}
