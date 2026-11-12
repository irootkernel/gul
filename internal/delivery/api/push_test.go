package api

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/auth"
	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/push"
	"github.com/rootkernel/gul/internal/workspace"
)

type pushWireTransport func(*http.Request) (*http.Response, error)

func (f pushWireTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPushAuthenticatedRoutesOwnershipCSRFAndMinimalDelivery(t *testing.T) {
	f := newAuthFixture(t, true)
	if err := f.store.Presentation().CreateAttachment(t.Context(), workspace.Attachment{SubjectID: "owner", ID: "push-workspace", CanonicalRoot: f.fileRoot, ProviderID: "push-provider", FileDevice: "1", FileInode: "2", DisplayName: "Push fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Presentation().InsertBinding(t.Context(), bindingmodel.Binding{SubjectID: "owner", ID: "push-session", WorkspaceID: "push-workspace", RunID: "push-run", ControllerBindingID: "push-controller", ProviderSessionID: "push-provider-session"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dispatched := make(chan []byte, 1)
	service, err := push.NewService(ctx, f.store.Push(), pushWireTransport(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		if r.Method != "POST" || r.URL.Host != "fcm.googleapis.com" || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("Authorization") == "" {
			t.Error("Web Push request contract")
		}
		dispatched <- body
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(""))}, nil
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { defer close(stopped); service.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-stopped })
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Push: &PushHandler{Core: f.core, Service: service, Principal: func(context.Context) (app.Principal, error) { return app.Principal{Subject: "forged"}, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	token, csrf := loginFixture(t, f, "")
	tick := time.Now()
	f.boundary.now = func() time.Time { tick = tick.Add(2 * time.Second); return tick }
	call := func(path, body, sessionToken, csrfToken, origin string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, f.server.URL+path, strings.NewReader(body))
		if origin == "" {
			origin = f.server.URL
		}
		req.Header.Set("Origin", origin)
		req.Header.Set(BrowserHeader, "1")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		if sessionToken != "" {
			req.Header.Set("Cookie", SessionCookie+"="+sessionToken)
		}
		if csrfToken != "" {
			req.Header.Set(CSRFHeader, csrfToken)
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, req)
		return w
	}
	for _, path := range []string{rpc.PushServiceGetVapidKeyProcedure, rpc.PushServiceSubscribeProcedure, rpc.PushServiceUnsubscribeProcedure, rpc.PushServiceSendTestProcedure} {
		if got := call(path, "{}", token, "", ""); got.Code != http.StatusForbidden {
			t.Fatal("CSRF", path, got.Code)
		}
		if got := call(path, "{}", "", "", ""); got.Code != http.StatusUnauthorized {
			t.Fatal("anonymous", path, got.Code)
		}
		if got := call(path, "{}", token, csrf, "https://evil.example"); got.Code != http.StatusForbidden {
			t.Fatal("origin", path, got.Code)
		}
	}
	status := call(rpc.PushServiceGetVapidKeyProcedure, "{}", token, csrf, "")
	if status.Code != 200 || status.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("status", status.Code)
	}
	var decoded struct {
		PublicKey      string `json:"publicKey"`
		SubscriptionID string `json:"subscriptionId"`
	}
	if err := json.Unmarshal(status.Body.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	public, err := base64.StdEncoding.DecodeString(decoded.PublicKey)
	if err != nil || len(public) != 65 || decoded.SubscriptionID != "" {
		t.Fatal("public-only status", err)
	}
	for _, secret := range []string{"privateKey", "endpoint", "authSecret", token, auth.SecretDigest(token)} {
		if strings.Contains(status.Body.String(), secret) {
			t.Fatal("private status field")
		}
	}
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	registration := map[string]string{"endpoint": "https://fcm.googleapis.com/wp/api-fixture", "publicKey": base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()), "authSecret": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{4}, 16))}
	body, _ := json.Marshal(registration)
	registered := call(rpc.PushServiceSubscribeProcedure, string(body), token, csrf, "")
	if registered.Code != 200 {
		t.Fatal("registration", registered.Code, registered.Body.String())
	}
	var response struct {
		ID string `json:"subscriptionId"`
	}
	if json.Unmarshal(registered.Body.Bytes(), &response) != nil || !auth.ValidSecret(response.ID) {
		t.Fatal("registration identity")
	}
	other, err := f.boundary.Sessions.Issue(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]string{"subscriptionId": response.ID, "sessionId": "push-session"})
	if got := call(rpc.PushServiceSendTestProcedure, string(payload), other.Token, other.CSRF, ""); got.Code != 404 {
		t.Fatal("other login used registration", got.Code)
	}
	unsubscribe, _ := json.Marshal(map[string]string{"subscriptionId": response.ID})
	if got := call(rpc.PushServiceUnsubscribeProcedure, string(unsubscribe), other.Token, other.CSRF, ""); got.Code != 200 {
		t.Fatal("idempotent foreign unsubscribe", got.Code)
	}
	if got := call(rpc.PushServiceSendTestProcedure, string(payload), token, csrf, ""); got.Code != 200 || !strings.Contains(got.Body.String(), `"queued":true`) {
		t.Fatal("test admission", got.Code, got.Body.String())
	}
	select {
	case wire := <-dispatched:
		if len(wire) > 4096 || len(wire) < 103 || bytes.Contains(wire, []byte("push-session")) {
			t.Fatal("unbounded or unencrypted wire")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("queued test not dispatched")
	}
	registration["endpoint"] = "https://fcm.googleapis.com.evil.example/private-canary"
	body, _ = json.Marshal(registration)
	if got := call(rpc.PushServiceSubscribeProcedure, string(body), token, csrf, ""); got.Code != 400 || strings.Contains(got.Body.String(), "private-canary") {
		t.Fatal("endpoint validation", got.Code)
	}
	if got := call(rpc.PushServiceSendTestProcedure, `{"subscriptionId":"`+response.ID+`","sessionId":"foreign-session"}`, token, csrf, ""); got.Code != 404 {
		t.Fatal("unowned session", got.Code)
	}
	if got := call(rpc.PushServiceUnsubscribeProcedure, string(unsubscribe), token, csrf, ""); got.Code != 200 {
		t.Fatal("unsubscribe", got.Code)
	}
	if got := call(rpc.PushServiceSendTestProcedure, string(payload), token, csrf, ""); got.Code != 404 {
		t.Fatal("unsubscribed send", got.Code)
	}
	if _, err = f.client.Logout(ctx, authHeaders(f, &gulv2.LogoutRequest{}, token, csrf)); err != nil {
		t.Fatal(err)
	}
	if got := call(rpc.PushServiceGetVapidKeyProcedure, "{}", token, csrf, ""); got.Code != 401 {
		t.Fatal("logged-out status", got.Code)
	}
}
