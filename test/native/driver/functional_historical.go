package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	authcore "github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/host"
	"golang.org/x/sys/unix"
)

var errHistoricalGul = errors.New("historical Gul interface unavailable")

type historicalOwner struct {
	Version    int    `json:"version"`
	PID        int    `json:"pid"`
	Origin     string `json:"origin"`
	Instance   string `json:"instance"`
	Capability string `json:"capability"`
}

func decodeHistoricalJSON(body []byte, target any) error {
	if len(body) > 4096 {
		return errHistoricalGul
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		return errHistoricalGul
	}
	return nil
}

func historicalOwnerFor(root, origin string, pid int) (historicalOwner, error) {
	fd, err := unix.Open(filepath.Join(root, "core.json"), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return historicalOwner{}, errHistoricalGul
	}
	f := os.NewFile(uintptr(fd), "historical owner")
	defer f.Close()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || int(st.Uid) != os.Getuid() || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0777 != 0600 || st.Nlink != 1 {
		return historicalOwner{}, errHistoricalGul
	}
	body, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return historicalOwner{}, errHistoricalGul
	}
	defer clear(body)
	var owner historicalOwner
	if decodeHistoricalJSON(body, &owner) != nil || owner.Version != 1 || pid <= 0 || owner.PID != pid ||
		owner.Origin != origin || !authcore.ValidSecret(owner.Instance) || !authcore.ValidSecret(owner.Capability) {
		return historicalOwner{}, errHistoricalGul
	}
	return owner, nil
}

func decodeHistoricalBootstrap(body []byte, instance, challenge string) (string, error) {
	var result struct {
		Instance        string `json:"instance"`
		Challenge       string `json:"challenge"`
		SetupCredential string `json:"setupCredential"`
	}
	if decodeHistoricalJSON(body, &result) != nil || result.Instance != instance || result.Challenge != challenge ||
		(result.SetupCredential != "" && !authcore.ValidSecret(result.SetupCredential)) {
		return "", errHistoricalGul
	}
	return result.SetupCredential, nil
}

// Only the explicitly selected, pinned historical leg uses this bootstrap.
func attachHistoricalGul(ctx context.Context, root string, pid int) (host.Attachment, error) {
	verified, err := host.Verify(ctx, root)
	if err != nil {
		return host.Attachment{}, errHistoricalGul
	}
	owner, err := historicalOwnerFor(root, verified.Origin, pid)
	if err != nil {
		return host.Attachment{}, err
	}
	cert, err := x509.ParseCertificate(verified.CertificateDER)
	if err != nil {
		return host.Attachment{}, errHistoricalGul
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{
		MinVersion: tls.VersionTLS12, RootCAs: roots,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) != 1 || !bytes.Equal(state.PeerCertificates[0].Raw, verified.CertificateDER) {
				return errHistoricalGul
			}
			return nil
		},
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	challenge := authcore.NewSecret()
	body, _ := json.Marshal(map[string]string{"challenge": challenge})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, verified.Origin+"/_gul/native-bootstrap", bytes.NewReader(body))
	if err != nil {
		return host.Attachment{}, errHistoricalGul
	}
	req.Header.Set(host.NativeHeader, owner.Capability)
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return host.Attachment{}, errHistoricalGul
	}
	defer response.Body.Close()
	body, err = io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil || response.StatusCode != http.StatusOK {
		return host.Attachment{}, errHistoricalGul
	}
	defer clear(body)
	setup, err := decodeHistoricalBootstrap(body, owner.Instance, challenge)
	if err != nil {
		return host.Attachment{}, err
	}
	verified.SetupCredential = setup
	return verified, nil
}

const historicalWorkspaceRoute = "/gul.v1.WorkspacePresentationService/RegisterFromAllowlistPath"

func (r *runner) registerHistoricalWorkspace(ctx context.Context) (string, error) {
	payload := &struct {
		RootID       string `json:"rootId"`
		RelativePath string `json:"relativePath"`
	}{"root-1", "."}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.origin+historicalWorkspaceRoute, bytes.NewReader(body))
	if err != nil {
		return "", errHistoricalGul
	}
	req.Header = auth(r, payload, true).Header().Clone()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	response, err := r.http.Do(req)
	if err != nil {
		return "", errHistoricalGul
	}
	defer response.Body.Close()
	body, err = io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil || response.StatusCode != http.StatusOK {
		return "", errHistoricalGul
	}
	var result struct {
		Workspace *struct {
			ID string `json:"workspaceId"`
		} `json:"workspace"`
	}
	if len(body) > 4096 || json.Unmarshal(body, &result) != nil || result.Workspace == nil || result.Workspace.ID == "" {
		return "", errHistoricalGul
	}
	return result.Workspace.ID, nil
}

func (r *runner) historicalWorkspace() string {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	for {
		listed, err := r.sessionClient().ListSessions(ctx, auth(r, &v2.ListSessionsRequest{Limit: 1}, false))
		if err == nil && len(listed.Msg.Workspaces) > 0 {
			return listed.Msg.Workspaces[0].WorkspaceId
		}
		if err == nil {
			if id, err := r.registerHistoricalWorkspace(ctx); err == nil {
				must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "historical-workspace", "workspace_id": id, "route": historicalWorkspaceRoute}))
				return id
			}
		}
		select {
		case <-ctx.Done():
			panic(errHistoricalGul)
		case <-time.After(200 * time.Millisecond):
		}
	}
}
