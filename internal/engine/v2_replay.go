package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"

	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
)

const maxReplayBytes = 1 << 20

var safeFileKey = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,128}$`)

// V2WriteStore owns private 0700 directories for frozen public.v2 replay bytes,
// creation initial-draft text, and session image attachments.
// No capability secret or absolute controller carrier path is ever written here.
type V2WriteStore struct {
	Root string
}

func (s V2WriteStore) ensureSubdir(sub string) (string, error) {
	if s.Root == "" || !filepath.IsAbs(s.Root) || filepath.Clean(s.Root) != s.Root {
		return "", ErrInvalid
	}
	if err := validatePrivateDir(filepath.Dir(s.Root)); err != nil {
		return "", err
	}
	if err := ensurePrivateDir(s.Root); err != nil {
		return "", err
	}
	dir := filepath.Join(s.Root, sub)
	if err := ensurePrivateDir(dir); err != nil {
		return "", err
	}
	return dir, nil
}

func ensurePrivateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return validatePrivateDir(path)
}

func validatePrivateDir(path string) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != filepath.Clean(path) {
		return ErrInvalid
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() || !info.IsDir() || info.Mode().Perm() != 0700 || info.Mode()&os.ModeSymlink != 0 {
		return ErrInvalid
	}
	return nil
}

func writePrivateExclusive(dir, name string, data []byte) (string, error) {
	if !safeFileKey.MatchString(name) || strings.Contains(name, "..") {
		return "", ErrInvalid
	}
	full := filepath.Join(dir, name)
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	complete := false
	defer func() {
		f.Close()
		if !complete {
			_ = os.Remove(full)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return "", err
	}
	if err = f.Sync(); err != nil {
		return "", err
	}
	if err = syncDir(dir); err != nil {
		return "", err
	}
	complete = true
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func readPrivateVerified(dir, name, expectedSHA256 string, maxBytes int64) ([]byte, string, error) {
	if !safeFileKey.MatchString(name) || strings.Contains(name, "..") || len(expectedSHA256) != 64 {
		return nil, "", ErrInvalid
	}
	full := filepath.Join(dir, name)
	info, err := os.Lstat(full)
	if err != nil {
		return nil, "", err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Mode()&os.ModeSymlink != 0 {
		return nil, "", ErrInvalid
	}
	if info.Size() > maxBytes {
		return nil, "", ErrInvalid
	}
	fd, err := syscall.Open(full, syscall.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, "", err
	}
	f := os.NewFile(uintptr(fd), full)
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || opened.Mode().Perm() != 0600 || !os.SameFile(info, opened) {
		return nil, "", ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		return nil, "", ErrInvalid
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != expectedSHA256 {
		return nil, "", ErrInvalid
	}
	return data, full, nil
}

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// WriteStartRun freezes a StartRunRequest without transient RequestContext or
// controller AbsoluteFilePath.
func (s V2WriteStore) WriteStartRun(attemptID string, req *publicv2.StartRunRequest) (string, string, error) {
	if req == nil || !safeFileKey.MatchString(attemptID) {
		return "", "", ErrInvalid
	}
	dir, err := s.ensureSubdir("replay")
	if err != nil {
		return "", "", err
	}
	frozen := proto.Clone(req).(*publicv2.StartRunRequest)
	frozen.Context = nil
	if frozen.Controller != nil {
		frozen.Controller.AbsoluteFilePath = ""
	}
	if frozen.Workspace != nil {
		frozen.Workspace.AbsolutePath = ""
	}
	data, err := (proto.MarshalOptions{Deterministic: true}).Marshal(frozen)
	if err != nil || len(data) == 0 || len(data) > maxReplayBytes {
		return "", "", ErrInvalid
	}
	name := "start-" + attemptID + ".pb"
	digest, err := writePrivateExclusive(dir, name, data)
	if err != nil {
		return "", "", err
	}
	return "replay/" + name, digest, nil
}

func (s V2WriteStore) ReadStartRun(relpath, expectedSHA256 string) (*publicv2.StartRunRequest, error) {
	name, ok := strings.CutPrefix(relpath, "replay/")
	if !ok {
		return nil, ErrInvalid
	}
	dir, err := s.ensureSubdir("replay")
	if err != nil {
		return nil, err
	}
	data, _, err := readPrivateVerified(dir, name, expectedSHA256, maxReplayBytes)
	if err != nil {
		return nil, err
	}
	var out publicv2.StartRunRequest
	if err := proto.Unmarshal(data, &out); err != nil {
		return nil, ErrInvalid
	}
	return &out, nil
}

// WriteSubmitTurn freezes a SubmitTurnRequest without transient RequestContext,
// controller AbsoluteFilePath, workspace AbsolutePath, or image AbsoluteFilePath.
func (s V2WriteStore) WriteSubmitTurn(attemptID string, req *publicv2.SubmitTurnRequest) (string, string, error) {
	if req == nil || !safeFileKey.MatchString(attemptID) {
		return "", "", ErrInvalid
	}
	dir, err := s.ensureSubdir("replay")
	if err != nil {
		return "", "", err
	}
	frozen := proto.Clone(req).(*publicv2.SubmitTurnRequest)
	frozen.Context = nil
	if frozen.Controller != nil {
		frozen.Controller.AbsoluteFilePath = ""
	}
	if frozen.Run != nil && frozen.Run.Workspace != nil {
		frozen.Run.Workspace.AbsolutePath = ""
	}
	for _, img := range frozen.Images {
		img.AbsoluteFilePath = ""
	}
	data, err := (proto.MarshalOptions{Deterministic: true}).Marshal(frozen)
	if err != nil || len(data) == 0 || len(data) > maxReplayBytes {
		return "", "", ErrInvalid
	}
	name := "submit-" + attemptID + ".pb"
	digest, err := writePrivateExclusive(dir, name, data)
	if err != nil {
		return "", "", err
	}
	return "replay/" + name, digest, nil
}

func (s V2WriteStore) ReadSubmitTurn(relpath, expectedSHA256 string) (*publicv2.SubmitTurnRequest, error) {
	name, ok := strings.CutPrefix(relpath, "replay/")
	if !ok {
		return nil, ErrInvalid
	}
	dir, err := s.ensureSubdir("replay")
	if err != nil {
		return nil, err
	}
	data, _, err := readPrivateVerified(dir, name, expectedSHA256, maxReplayBytes)
	if err != nil {
		return nil, err
	}
	var out publicv2.SubmitTurnRequest
	if err := proto.Unmarshal(data, &out); err != nil {
		return nil, ErrInvalid
	}
	return &out, nil
}

func (s V2WriteStore) WriteInitialDraft(attemptID, text string) (string, string, error) {
	if !safeFileKey.MatchString(attemptID) || text == "" || !utf8.ValidString(text) || len(text) > provider.MaximumInline {
		return "", "", ErrInvalid
	}
	dir, err := s.ensureSubdir("initial-drafts")
	if err != nil {
		return "", "", err
	}
	name := "draft-" + attemptID + ".txt"
	digest, err := writePrivateExclusive(dir, name, []byte(text))
	if err != nil {
		return "", "", err
	}
	return "initial-drafts/" + name, digest, nil
}

func (s V2WriteStore) ReadInitialDraft(relpath, expectedSHA256 string) (string, error) {
	name, ok := strings.CutPrefix(relpath, "initial-drafts/")
	if !ok {
		return "", ErrInvalid
	}
	dir, err := s.ensureSubdir("initial-drafts")
	if err != nil {
		return "", err
	}
	data, _, err := readPrivateVerified(dir, name, expectedSHA256, provider.MaximumInline)
	if err != nil || !utf8.Valid(data) {
		return "", ErrInvalid
	}
	return string(data), nil
}

func (s V2WriteStore) WriteAttachment(relativeName string, data []byte) (string, error) {
	if len(data) == 0 || len(data) > 4194304 {
		return "", ErrInvalid
	}
	dir, err := s.ensureSubdir("attachments")
	if err != nil {
		return "", err
	}
	return writePrivateExclusive(dir, relativeName, data)
}

func (s V2WriteStore) VerifyAttachment(a Attachment) (string, error) {
	dir, err := s.ensureSubdir("attachments")
	if err != nil {
		return "", err
	}
	data, full, err := readPrivateVerified(dir, a.RelativeName, a.SHA256, 4194304)
	if err != nil || uint64(len(data)) != a.ByteLength {
		return "", ErrInvalid
	}
	return full, nil
}

func (s V2WriteStore) RemoveRelpath(relpath string) {
	if relpath == "" || s.Root == "" {
		return
	}
	var sub, name string
	switch {
	case strings.HasPrefix(relpath, "replay/"):
		sub, name = "replay", strings.TrimPrefix(relpath, "replay/")
	case strings.HasPrefix(relpath, "initial-drafts/"):
		sub, name = "initial-drafts", strings.TrimPrefix(relpath, "initial-drafts/")
	default:
		return
	}
	if !safeFileKey.MatchString(name) {
		return
	}
	dir, err := s.ensureSubdir(sub)
	if err != nil {
		return
	}
	_ = os.Remove(filepath.Join(dir, name))
	_ = syncDir(dir)
}

func (s V2WriteStore) RemoveAttachments(relativeNames []string) {
	if len(relativeNames) == 0 || s.Root == "" {
		return
	}
	dir, err := s.ensureSubdir("attachments")
	if err != nil {
		return
	}
	for _, name := range relativeNames {
		if safeFileKey.MatchString(name) && !strings.Contains(name, "..") {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
	_ = syncDir(dir)
}

func (s V2WriteStore) SweepOrphans(retained map[string]bool) {
	if s.Root == "" || retained == nil {
		return
	}
	for _, sub := range []string{"replay", "initial-drafts", "attachments"} {
		dir := filepath.Join(s.Root, sub)
		if err := validatePrivateDir(dir); err != nil {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		removed := false
		for _, entry := range entries {
			name := entry.Name()
			if !entry.Type().IsRegular() || !safeFileKey.MatchString(name) {
				continue
			}
			if !retained[sub+"/"+name] {
				_ = os.Remove(filepath.Join(dir, name))
				removed = true
			}
		}
		if removed {
			_ = syncDir(dir)
		}
	}
}
