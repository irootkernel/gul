package contracts

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/domain"
)

type ContractFormat string

const (
	ContractSingle ContractFormat = "single"
	ContractBundle ContractFormat = "bundle"
)

type ContractFile struct {
	Path  string // POSIX path relative to the declared logical root.
	Bytes []byte
}

// ContractFiles describes one caller-verified logical root. For non-JSON
// contracts the caller resolves the references and supplies the complete file set.
type ContractFiles struct {
	Format     ContractFormat
	Entrypoint string
	Files      []ContractFile
}

func RawDigest(raw []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }

func validDigest(value string) bool {
	hexValue, ok := strings.CutPrefix(value, "sha256:")
	_, err := hex.DecodeString(hexValue)
	return ok && err == nil && len(hexValue) == 2*sha256.Size && hexValue == strings.ToLower(hexValue)
}

func validContractPath(name string) bool {
	return name != "" && name != "." && name != ".." && utf8.ValidString(name) &&
		path.Clean(name) == name && !path.IsAbs(name) && !strings.HasPrefix(name, "../") &&
		!strings.ContainsAny(name, "\\\x00")
}

func ContractDigest(contract ContractFiles) (string, error) {
	if !validContractPath(contract.Entrypoint) {
		return "", fmt.Errorf("%w: invalid contract entrypoint", ErrIncompatible)
	}
	files := make(map[string][]byte, len(contract.Files))
	for _, file := range contract.Files {
		if _, dup := files[file.Path]; dup || !validContractPath(file.Path) {
			return "", fmt.Errorf("%w: duplicate or invalid contract file path", ErrIncompatible)
		}
		files[file.Path] = file.Bytes
	}
	entry, ok := files[contract.Entrypoint]
	if !ok {
		return "", fmt.Errorf("%w: missing contract entrypoint", ErrIncompatible)
	}
	switch contract.Format {
	case ContractSingle:
		if len(files) != 1 {
			return "", fmt.Errorf("%w: single contract needs exactly one file", ErrIncompatible)
		}
		if err := checkContractReferences(contract.Entrypoint, files); err != nil {
			return "", err
		}
		return RawDigest(entry), nil
	case ContractBundle:
		if err := checkContractReferences(contract.Entrypoint, files); err != nil {
			return "", err
		}
		return "sha256:" + hex.EncodeToString(bundleHash(contract).Sum(nil)), nil
	default:
		return "", fmt.Errorf("%w: unknown contract file format", ErrIncompatible)
	}
}

func bundleHash(contract ContractFiles) hash.Hash {
	files := slices.Clone(contract.Files)
	slices.SortFunc(files, func(a, b ContractFile) int { return strings.Compare(a.Path, b.Path) })
	h := sha256.New()
	h.Write([]byte{0x41, 0x51, 0x43, 0x42, 0x01})
	writeFrameBytes(h, []byte(contract.Entrypoint))
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(files))))
	for _, file := range files {
		writeFrameBytes(h, []byte(file.Path))
		writeFrameBytes(h, file.Bytes)
	}
	return h
}

func writeFrameBytes(h hash.Hash, value []byte) {
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(value))))
	h.Write(value)
}

func checkContractReferences(entry string, files map[string][]byte) error {
	visited := map[string]bool{}
	parsed := map[string]any{}
	opaque := false
	var visit func(string, string) error
	visit = func(name, fragment string) error {
		raw, ok := files[name]
		if !ok {
			return fmt.Errorf("%w: missing contract reference", ErrIncompatible)
		}
		if visited[name] {
			if doc, ok := parsed[name]; ok {
				return checkFragment(doc, fragment)
			}
			return nil
		}
		visited[name] = true
		trimmed := bytes.TrimSpace(raw)
		if strings.EqualFold(path.Ext(name), ".json") || json.Valid(trimmed) ||
			(len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') && path.Ext(name) == "") {
			doc, err := parseJSON(raw)
			if err != nil {
				return err
			}
			parsed[name] = doc
			if err := checkFragment(doc, fragment); err != nil {
				return err
			}
			return walkReferences(doc, true, func(ref string) error {
				target, fragment, err := contractReference(name, ref)
				if err != nil {
					return err
				}
				return visit(target, fragment)
			})
		}
		opaque = true
		return nil
	}
	if err := visit(entry, ""); err != nil {
		return err
	}
	if opaque {
		// The caller enumerates references originating in opaque files. Check
		// the references in any JSON files reached through those files as well.
		for name := range files {
			if err := visit(name, ""); err != nil {
				return err
			}
		}
	} else if len(visited) != len(files) {
		return fmt.Errorf("%w: unreachable contract file", ErrIncompatible)
	}
	return nil
}

func declaresSchemaID(doc any) bool {
	node, _ := doc.(object)
	_, declared := node["$id"]
	return declared
}

func walkReferences(doc any, atRoot bool, handle func(string) error) error {
	if !atRoot && declaresSchemaID(doc) {
		return fmt.Errorf("%w: nested $id is unsupported", ErrIncompatible)
	}
	switch doc := doc.(type) {
	case object:
		if value, exists := doc["$ref"]; exists {
			ref, ok := value.(string)
			if !ok {
				return fmt.Errorf("%w: invalid JSON reference", ErrIncompatible)
			}
			if err := handle(ref); err != nil {
				return err
			}
		}
		for _, value := range doc {
			if err := walkReferences(value, false, handle); err != nil {
				return err
			}
		}
	case []any:
		for _, value := range doc {
			if err := walkReferences(value, false, handle); err != nil {
				return err
			}
		}
	}
	return nil
}

func contractReference(source, ref string) (name, fragment string, err error) {
	u, err := url.Parse(ref)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.User != nil ||
		u.ForceQuery || u.RawQuery != "" || strings.HasPrefix(ref, "//") || path.IsAbs(u.Path) {
		return "", "", fmt.Errorf("%w: nonlocal contract reference", ErrIncompatible)
	}
	target := source
	if u.Path != "" {
		target = path.Join(path.Dir(source), u.Path)
	}
	if !validContractPath(target) {
		return "", "", fmt.Errorf("%w: contract reference escapes the logical root", ErrIncompatible)
	}
	return target, u.Fragment, nil
}

func checkFragment(doc any, fragment string) error {
	if fragment == "" {
		return nil
	}
	if _, ok := fragmentValue(doc, fragment); !ok {
		return fmt.Errorf("%w: unresolved JSON reference fragment", ErrIncompatible)
	}
	return nil
}

func fragmentValue(doc any, fragment string) (any, bool) {
	if fragment == "" {
		return doc, true
	}
	if !strings.HasPrefix(fragment, "/") {
		var found object
		count := countAnchors(doc, fragment, &found, true)
		return found, count == 1
	}
	for _, token := range strings.Split(fragment[1:], "/") {
		key := strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		if pointerToken(key) != token {
			return nil, false
		}
		switch node := doc.(type) {
		case object:
			var exists bool
			doc, exists = node[key]
			if !exists {
				return nil, false
			}
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(node) || strconv.Itoa(i) != key {
				return nil, false
			}
			doc = node[i]
		default:
			return nil, false
		}
		if declaresSchemaID(doc) {
			return nil, false
		}
	}
	return doc, true
}

// countAnchors returns -1 if the search encounters an unsupported scope.
func countAnchors(doc any, anchor string, found *object, atRoot bool) int {
	if !atRoot && declaresSchemaID(doc) {
		return -1
	}
	count := 0
	switch doc := doc.(type) {
	case object:
		if doc["$anchor"] == anchor {
			*found = doc
			count++
		}
		for _, value := range doc {
			n := countAnchors(value, anchor, found, false)
			if n < 0 {
				return -1
			}
			count += n
		}
	case []any:
		for _, value := range doc {
			n := countAnchors(value, anchor, found, false)
			if n < 0 {
				return -1
			}
			count += n
		}
	}
	return count
}

type APIPin struct {
	Tool           domain.ToolID
	Base           string
	ContractKind   string
	Envelope       string
	ContractDigest string
	ManifestDigest string
}

// VerifyAPIPin checks the announced and computed digests against Gul's
// registration. The manifest pin covers its original bytes independently.
func VerifyAPIPin(pin APIPin, describe Describe, files ContractFiles, manifest []byte) error {
	if pin.Tool == "" || describe.Tool != pin.Tool {
		return fmt.Errorf("%w: API tool identity", ErrIncompatible)
	}
	for _, api := range describe.API {
		if api.Base != pin.Base {
			continue
		}
		if pin.ContractKind == "" || pin.Envelope == "" || api.Contract != pin.ContractKind ||
			api.Envelope != pin.Envelope || api.Digest != pin.ContractDigest {
			return fmt.Errorf("%w: API declaration", ErrIncompatible)
		}
		digest, err := ContractDigest(files)
		if err != nil {
			return err
		}
		if digest != pin.ContractDigest || RawDigest(manifest) != pin.ManifestDigest {
			return fmt.Errorf("%w: contract or manifest digest", ErrIncompatible)
		}
		return nil
	}
	return fmt.Errorf("%w: API base", ErrIncompatible)
}

// VerifyDolgoraePin checks D32's two identities. The built-in client remains
// the owner of the pin values and of Dolgorae's responses.
func VerifyDolgoraePin(openAPI []byte, apiVersion, expectedDigest, expectedVersion string) error {
	if expectedVersion == "" || apiVersion != expectedVersion ||
		RawDigest(openAPI) != "sha256:"+strings.TrimPrefix(expectedDigest, "sha256:") {
		return fmt.Errorf("%w: Dolgorae OpenAPI or API version", ErrIncompatible)
	}
	return nil
}

const (
	PodwayV0219Digest   = "sha256:5adf1b330eadafaf6f5e72f3741d0289c76a6d1753fb39a88ee0fd3ccae0c5ea"
	PodwayV0220Digest   = "sha256:313a71b0c85195731a364ec61b7ebc2477d6a6568a439cc8391633e979d22804"
	PodwayGeneration    = "2"
	PodwayObserveID     = "--contract-generation " + PodwayGeneration + " observe"
	PodwayContextShowID = "context show"
)

type podwayReadContract struct {
	id, route, command, schema string
	remote                     bool
}

// Gul read IDs and their exact producer bindings.
var podwayReadSet = [...]podwayReadContract{
	{"status --compact", "session.status", "status --compact", podwayStatusV1, true},
	{PodwayObserveID, "session.observe", "observe", podwayObserveV8, true},
	{"history dag", "history.dag", "history dag", podwayDAGV1, true},
	{"history attempts", "history.attempts", "history attempts", podwayAttemptsV1, true},
	{"history blockers", "history.blockers", "history blockers", podwayBlockersV1, true},
	{"history goal-revisions", "history.goal_revisions", "history goal-revisions", podwayGoalsV1, true},
	{"history item", "history.item", "history item", podwayItemV1, false},
	{"group list", "group.list", "group list", podwayGroupListV1, true},
	{"group show", "group.show", "group show", podwayGroupShowV1, true},
	{"group prior-work", "group.prior_work", "group prior-work", podwayPriorWorkV1, true},
	{"archive list", "session.archive_list", "archive list", podwayArchiveListV2, true},
	{"archive list", "session.archive_list", "archive list --limit", PodwayArchiveListV3, true},
	{"archive show", "session.archive_show", "archive show", podwayArchiveShowV1, true},
	{PodwayContextShowID, "session.context", "context show", PodwaySessionContextV1, true},
}

func podwayReads() []CLIRead {
	reads := make([]CLIRead, 0, len(podwayReadSet))
	for _, row := range podwayReadSet {
		if row.schema == PodwayArchiveListV3 || row.id == PodwayContextShowID {
			continue
		}
		reads = append(reads, CLIRead{Command: row.command, Route: new(row.route), Schema: row.schema,
			Target: new("worktree"), Remote: new(row.remote), Class: "read"})
	}
	return reads
}

func PodwayReadIDs() []string {
	ids := make([]string, 0, len(podwayReadSet))
	for _, row := range podwayReadSet {
		if row.schema == PodwayArchiveListV3 || row.id == PodwayContextShowID {
			continue
		}
		ids = append(ids, row.id)
	}
	return ids
}

// PodwayRequiresSessionContext reports whether the verified Podway contract
// handshake requires the 36th I4 read row (route: "session.context", delivered
// in Podway v0.2.20 XREFS). Earlier v0.2.19 interim and PANEL builds omit it.
func PodwayRequiresSessionContext(handshake Handshake) bool {
	return handshake.ContractManifestDigest == PodwayV0220Digest
}

func PodwayReadBinding(entry CLIRead, interim bool) (id, schema string, remote bool) {
	binding := entry.Binding()
	for _, row := range podwayReadSet {
		if row.id == "archive list" && (interim && row.schema == PodwayArchiveListV3 ||
			!interim && row.schema == podwayArchiveListV2) {
			continue
		}
		if binding == [2]string{row.route, row.command} {
			return row.id, row.schema, row.remote
		}
	}
	return "", "", false
}
