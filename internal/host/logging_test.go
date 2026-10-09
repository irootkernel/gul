package host

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/logging"
	"github.com/rootkernel/gul/internal/storage"
)

func TestHostOwnsLogsOnlyUnderItsCoreLock(t *testing.T) {
	c := config(t)
	c.LogDirectory = filepath.Join(c.DataDirectory, "logs")
	owner := New(c)
	if err := owner.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	if log, err := logging.Open(c.LogDirectory); !errors.Is(err, logging.ErrBusy) {
		if log != nil {
			log.Close()
		}
		t.Fatal("host did not own log", err)
	}
	if err := New(c).Start(t.Context()); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatal("second host opened log before checking core lock", err)
	}
	if err := owner.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(c.LogDirectory, "gul.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), string(logging.HostStarted)) || !strings.Contains(string(data), string(logging.HostStopped)) {
		t.Fatal("host lifecycle missing")
	}
	if strings.Contains(string(data), c.DataDirectory) {
		t.Fatal("host path logged")
	}
	log, err := logging.Open(c.LogDirectory)
	if err != nil {
		t.Fatal("stopped host retained log", err)
	}
	log.Close()
}

func TestFailedStartupLogsFailureWhileRetainingUnsettledOwnership(t *testing.T) {
	c := config(t)
	c.LogDirectory = filepath.Join(c.DataDirectory, "logs")
	lifecycle := &stopLifecycle{fails: true}
	c.Lifecycle = lifecycle
	c.Features = func(core *app.Core, store *storage.Store) api.FeatureHandlers {
		if err := os.WriteFile(filepath.Join(c.DataDirectory, "core.json"), []byte("unsafe owner record"), 0644); err != nil {
			t.Fatal(err)
		}
		return defaultFeatures(core, store)
	}
	h := New(c)
	t.Cleanup(func() {
		lifecycle.fails = false
		if err := h.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	if err := h.Start(t.Context()); err == nil {
		t.Fatal("unsafe publication accepted")
	}
	check := func(stopped bool) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(c.LogDirectory, "gul.log"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Count(text, string(logging.HostFailed)) != 1 || strings.Contains(text, c.DataDirectory) || strings.Contains(text, string(logging.HostStopped)) != stopped {
			t.Fatal("startup failure or settlement event missing or exposed")
		}
	}
	check(false)
	if log, err := logging.Open(c.LogDirectory); !errors.Is(err, logging.ErrBusy) {
		if log != nil {
			log.Close()
		}
		t.Fatal("unsettled startup released log ownership", err)
	}
	if err := New(c).Start(t.Context()); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatal("unsettled startup released core ownership", err)
	}
	if err := h.Stop(t.Context()); err == nil {
		t.Fatal("failed stop accepted")
	}
	check(false)
	lifecycle.fails = false
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(true)
	log, err := logging.Open(c.LogDirectory)
	if err != nil {
		t.Fatal("settled startup retained log ownership", err)
	}
	log.Close()
}

func TestFailedHostStartupClosesLogOwner(t *testing.T) {
	c := config(t)
	c.LogDirectory = filepath.Join(c.DataDirectory, "logs")
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	c.Port = listener.Addr().(*net.TCPAddr).Port
	if err := New(c).Start(t.Context()); !errors.Is(err, ErrPortCollision) {
		t.Fatal("collision missing", err)
	}
	data, err := os.ReadFile(filepath.Join(c.LogDirectory, "gul.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), string(logging.HostFailed)) || strings.Contains(string(data), c.DataDirectory) {
		t.Fatal("failed startup log missing or exposed")
	}
	log, err := logging.Open(c.LogDirectory)
	if err != nil {
		t.Fatal("startup failure retained log owner", err)
	}
	log.Close()
}
