package v2fixture

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	gulv2connect "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	gulconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/controller"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/host"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/encoding/protojson"
)

const Password = "isolated v2 acceptance password 2026"
const fixtureCapture = "provisioning-fixture.json"

type Fixture struct {
	Data, Workspace, Home string
	// TailnetHost is explicit test-host input; fixture controls remain stdin-only.
	TailnetHost        string
	Host               *host.Host
	Provider           *Provider
	Push               *PushCapture
	Runtime            *host.Runtime
	Store              *storage.Store
	HTTP               *http.Client
	transport          *http.Transport
	port               int
	recencyUnavailable atomic.Bool
}

type fixtureWorkspaceRecency struct {
	storage.EngineRepository
	unavailable *atomic.Bool
}

func (r fixtureWorkspaceRecency) LastUsedWorkspace(ctx context.Context, subject string) (string, error) {
	if r.unavailable.Load() {
		return "", errors.New("synthetic Workspace recency unavailable")
	}
	return r.EngineRepository.LastUsedWorkspace(ctx, subject)
}

func (f *Fixture) SetWorkspaceRecencyUnavailable(value bool) {
	f.recencyUnavailable.Store(value)
}

func New(data, workspaceRoot, providerHome string, port int) (*Fixture, error) {
	for _, path := range []string{data, workspaceRoot, providerHome} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return nil, errors.New("private canonical absolute fixture roots required")
		}
	}
	for _, path := range []string{workspaceRoot, providerHome} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, err
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || resolved != path {
			return nil, errors.New("fixture root alias refused")
		}
	}
	if port == 0 {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		port = listener.Addr().(*net.TCPAddr).Port
		listener.Close()
	}
	return &Fixture{Data: data, Workspace: workspaceRoot, Home: providerHome, port: port, Provider: NewProvider(workspaceRoot, providerHome), Push: NewPushCapture()}, nil
}
func (f *Fixture) Start(ctx context.Context) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	initial := gulconfig.Record{Schema: gulconfig.Schema, Revision: 1, Port: f.port,
		DolgoraeExecutable: executable, WorkspaceRoots: []string{f.Workspace}, Policies: []string{"fixture"},
		Defaults: gulconfig.Defaults{Profile: "fixture", Model: "fixture-model", Effort: "low", Role: "general", Policy: "fixture", EnterToSend: true}, SetupComplete: true, ProvisioningFile: fixtureCapture}
	settingsRoot := filepath.Join(f.Data, "settings")
	if err := os.MkdirAll(settingsRoot, 0700); err != nil {
		return err
	}
	if err := f.writeProvisioningCapture(ctx, filepath.Join(settingsRoot, fixtureCapture)); err != nil {
		return err
	}
	store, err := gulconfig.Open(settingsRoot, initial)
	if err != nil {
		return err
	}
	service := &settings.Service{Store: store, Effective: initial, Source: func() (provider.PublicV2Port, string) { return f.Provider, "assembled-v2-fixture" }}
	config := host.Config{Settings: service, DataDirectory: f.Data, Port: f.port, PushTransport: f.Push, Assemble: func(store *storage.Store) (host.Assembly, error) {
		caps := capabilities()
		carriers, err := controller.NewV2(ctx, store, f.Home, []string{f.Workspace}, caps)
		if err != nil {
			return host.Assembly{}, err
		}
		runtime, err := host.NewRuntimeV2(store, host.RuntimeConfig{
			V2Port: f.Provider, Carriers: carriers, Roots: []string{f.Workspace}, Policies: []string{"fixture"},
			V2WriteRoot: filepath.Join(f.Data, "v2-writes"), InputRoot: filepath.Join(f.Data, "input-images"), Provisioning: service.SelectProvisioning,
		}, caps)
		if err != nil {
			return host.Assembly{}, err
		}
		f.Runtime = runtime
		f.Store = store
		runtime.Reads.Repo = fixtureWorkspaceRecency{EngineRepository: store.Engine(), unavailable: &f.recencyUnavailable}
		return host.Assembly{Provider: runtime, Lifecycle: runtime, Features: runtime.Features}, nil
	}}
	if f.TailnetHost != "" {
		config.TailnetHost = f.TailnetHost
		config.ServeInspector = host.TailscaleInspector{HostPort: f.TailnetHost}
	}
	f.Host = host.New(config)
	if err := f.Host.Start(ctx); err != nil {
		return err
	}
	cert, err := x509.ParseCertificate(f.Host.CertificateDER())
	if err != nil {
		return err
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	f.transport = &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}}
	f.HTTP = &http.Client{Transport: f.transport, Timeout: 20 * time.Second}
	return nil
}

func (f *Fixture) writeProvisioningCapture(ctx context.Context, file string) error {
	if _, err := os.Stat(file); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	capture := struct {
		Schema string            `json:"schema"`
		Inputs []json.RawMessage `json:"inputs"`
	}{Schema: "gul.v2.provisioning-inputs/v1"}
	for _, root := range []string{f.Workspace, filepath.Join(f.Workspace, "secondary")} {
		for _, mode := range []string{"can_edit", "read_only"} {
			for _, choice := range [][2]string{{"fixture-model", "low"}, {"fixture-model", "high"}, {"fixture-alternate", "high"}, {"uncatalogued-model", "low"}, {"/fixture-private/capture-model", "low"}} {
				input, err := provisioning(ctx, f.Provider.workspaceID(root), root, mode, choice[0], choice[1])
				if err != nil {
					return err
				}
				raw, err := protojson.Marshal(input)
				if err != nil {
					return err
				}
				capture.Inputs = append(capture.Inputs, raw)
			}
		}
	}
	raw, err := json.Marshal(capture)
	if err != nil {
		return err
	}
	return os.WriteFile(file, raw, 0600)
}
func (f *Fixture) Initialize(ctx context.Context) (workspace.Attachment, error) {
	configured, err := f.Host.Boundary.Accounts.AccountConfigured(ctx)
	if err != nil {
		return workspace.Attachment{}, err
	}
	if !configured {
		attachment, err := host.Attach(ctx, f.Data)
		if err != nil {
			return workspace.Attachment{}, err
		}
		request := connect.NewRequest(&gulv2.FirstRunSetupRequest{Password: []byte(Password)})
		request.Header().Set("Origin", attachment.Origin)
		request.Header().Set(api.BrowserHeader, "1")
		request.Header().Set(api.SetupHeader, attachment.SetupCredential)
		if _, err = gulv2connect.NewAuthServiceClient(f.HTTP, attachment.Origin).FirstRunSetup(ctx, request); err != nil {
			return workspace.Attachment{}, err
		}
	}
	account, err := f.Store.Auth().PasswordAccount(ctx)
	if err != nil {
		return workspace.Attachment{}, err
	}
	return f.Runtime.Workspaces.RegisterFromAllowlistPath(ctx, account.SubjectID, "root-1", ".")
}

func (f *Fixture) RegisterSecondaryWorkspace(ctx context.Context) (workspace.Attachment, error) {
	if err := os.Mkdir(filepath.Join(f.Workspace, "secondary"), 0700); err != nil {
		return workspace.Attachment{}, err
	}
	account, err := f.Store.Auth().PasswordAccount(ctx)
	if err != nil {
		return workspace.Attachment{}, err
	}
	return f.Runtime.Workspaces.RegisterFromAllowlistPath(ctx, account.SubjectID, "root-1", "secondary")
}

func (f *Fixture) SetWorkspaceHidden(ctx context.Context, id string, hidden bool) error {
	account, err := f.Store.Auth().PasswordAccount(ctx)
	if err != nil {
		return err
	}
	return f.Store.Presentation().SetWorkspaceHidden(ctx, account.SubjectID, id, hidden)
}

func (f *Fixture) Stop(ctx context.Context) error {
	if f.transport != nil {
		f.transport.CloseIdleConnections()
	}
	if f.Host == nil {
		return nil
	}
	return f.Host.Stop(ctx)
}
func (f *Fixture) Restart(ctx context.Context) error {
	if err := f.Stop(ctx); err != nil {
		return err
	}
	return f.Start(ctx)
}
