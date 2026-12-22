package anchors

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	gitTimeout     = 5 * time.Second
	gitPathLimit   = 4096
	gitHeadLimit   = 128
	gitListLimit   = 1 << 20
	gitStderrLimit = 4096
)

var (
	errGitUnavailable = errors.New("git anchor command unavailable")
	errGitFailed      = errors.New("git anchor command failed")
	errGitOverflow    = errors.New("git anchor command exceeded output limit")
)

type gitCommand struct {
	binary string
	env    []string
}

var (
	gitLookupMu     sync.Mutex
	gitCachedPath   string
	gitCachedBinary string
	gitLookup       = scanGitBinary
)

func scanGitBinary(pathEnv string) (string, error) {
	for _, dir := range filepath.SplitList(pathEnv) {
		if !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, "git")
		if isExecutableFile(path) {
			return path, nil
		}
	}
	return "", errGitUnavailable
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && unix.Access(path, unix.X_OK) == nil
}

func resolveGitBinary(pathEnv string) (string, error) {
	gitLookupMu.Lock()
	cached := ""
	if gitCachedPath == pathEnv && gitCachedBinary != "" {
		cached = gitCachedBinary
	}
	lookup := gitLookup
	gitLookupMu.Unlock()

	if cached != "" && isExecutableFile(cached) {
		return cached, nil
	}
	resolved, err := lookup(pathEnv)
	if err != nil {
		if cached != "" {
			gitLookupMu.Lock()
			if gitCachedPath == pathEnv && gitCachedBinary == cached {
				gitCachedPath, gitCachedBinary = "", ""
			}
			gitLookupMu.Unlock()
		}
		return "", err
	}
	gitLookupMu.Lock()
	gitCachedPath, gitCachedBinary = pathEnv, resolved
	gitLookupMu.Unlock()
	return resolved, nil
}

func newGitCommand() (gitCommand, error) {
	path, err := resolveGitBinary(os.Getenv("PATH"))
	if err != nil {
		return gitCommand{}, errGitUnavailable
	}
	return gitCommand{binary: path, env: gitEnvironment(os.Environ())}, nil
}

func gitEnvironment(environ []string) []string {
	env := make([]string, 0, len(environ)+5)
	for _, entry := range environ {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "GIT_") || strings.HasPrefix(key, "DOLGORAE_") ||
			strings.HasPrefix(key, "AQUARIUM_") || key == "LC_ALL" {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0",
		"GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1")
}

type gitOutput struct {
	stdout []byte
	stderr []byte
	status int
}

type pipeOutput struct {
	data     []byte
	overflow bool
	err      error
}

func readGitPipe(pipe io.Reader, limit int64, out chan<- pipeOutput) {
	data, err := io.ReadAll(io.LimitReader(pipe, limit+1))
	out <- pipeOutput{data: data, overflow: int64(len(data)) > limit, err: err}
}

func (git gitCommand) run(parent context.Context, dir string, limit int64, args ...string) (gitOutput, error) {
	argv := append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-C", dir}, args...)
	cmd := exec.CommandContext(parent, git.binary, argv...)
	cmd.Env = git.env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = sync.OnceValue(func() error {
		err := unix.Kill(-cmd.Process.Pid, unix.SIGKILL)
		if errors.Is(err, unix.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	})
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return gitOutput{}, errGitUnavailable
	}
	defer stdout.Close()
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return gitOutput{}, errGitUnavailable
	}
	defer stderr.Close()
	if err := cmd.Start(); err != nil {
		if parent.Err() != nil {
			return gitOutput{}, parent.Err()
		}
		return gitOutput{}, errGitUnavailable
	}

	// Drain both pipes before Wait so cancellation also reaches descendants
	// holding an inherited pipe after the Git process itself has exited.
	out, diagnostic := make(chan pipeOutput, 1), make(chan pipeOutput, 1)
	go readGitPipe(stdout, limit, out)
	go readGitPipe(stderr, gitStderrLimit, diagnostic)
	var result gitOutput
	var readErr error
	for out != nil || diagnostic != nil {
		var pipe pipeOutput
		select {
		case pipe = <-out:
			result.stdout, out = pipe.data, nil
		case pipe = <-diagnostic:
			result.stderr, diagnostic = pipe.data, nil
		case <-parent.Done():
			readErr = parent.Err()
		}
		switch {
		case pipe.overflow:
			readErr = errGitOverflow
		case pipe.err != nil:
			readErr = errGitFailed
		}
		if readErr != nil {
			_ = cmd.Cancel()
			_ = stdout.Close()
			_ = stderr.Close()
			break
		}
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return gitOutput{}, readErr
	}
	if parent.Err() != nil {
		return gitOutput{}, parent.Err()
	}
	if waitErr != nil {
		var exit *exec.ExitError
		if !errors.As(waitErr, &exit) || exit.ExitCode() < 0 {
			return gitOutput{}, errGitFailed
		}
		result.status = exit.ExitCode()
	}
	return result, nil
}
