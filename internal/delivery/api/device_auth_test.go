package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/storage"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestDeviceAuthRPCProtectionAndSharedPasswordBudget(t *testing.T) {
	const origin = "https://127.0.0.1:17423"
	const password = "device audit password"
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(t.Context(), filepath.Join(dir, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	accounts := auth.NewService(store.Auth())
	grant, err := accounts.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	subject, err := accounts.FirstRunSetup(t.Context(), grant, []byte(password))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sessions := auth.NewSessionsWithClock(store.Auth(), func() time.Time { return now })
	boundary, err := NewBrowserBoundary(accounts, sessions, origin)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewAuthenticatedRoutes(boundary, FeatureHandlers{})
	if err != nil {
		t.Fatal(err)
	}
	first, err := sessions.IssueDevice(t.Context(), subject, auth.Device{Label: "Local browser", Origin: origin})
	if err != nil {
		t.Fatal(err)
	}
	second, err := sessions.Issue(t.Context(), subject)
	if err != nil {
		t.Fatal(err)
	}
	rpc := func(path string, message proto.Message, token, csrf, requestOrigin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := protojson.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, origin+path, bytes.NewReader(data))
		request.RemoteAddr = "127.0.0.1:40000"
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Connect-Protocol-Version", "1")
		request.Header.Set("Origin", requestOrigin)
		request.Header.Set(BrowserHeader, "1")
		browserFetchMetadata(request.Header)
		request.Header.Set(CSRFHeader, csrf)
		if token != "" {
			request.AddCookie(&http.Cookie{Name: SessionCookie, Value: token})
		}
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, request)
		if result.Code != want {
			t.Fatalf("%s = %d, want %d: %s", path, result.Code, want, result.Body.String())
		}
		return result
	}
	step := &gulv2.StepUpRequest{Password: []byte(password)}
	route := gulv2connect.AuthServiceStepUpProcedure
	rpc(route, step, "", "", origin, http.StatusUnauthorized)
	rpc(route, step, first.Token, second.CSRF, origin, http.StatusForbidden)
	rpc(route, step, first.Token, first.CSRF, "https://unverified.example", http.StatusForbidden)
	rpc(route, &gulv2.StepUpRequest{Password: []byte("wrong device password")}, first.Token, first.CSRF, origin, http.StatusUnauthorized)
	result := rpc(route, step, first.Token, first.CSRF, origin, http.StatusOK)
	var got gulv2.StepUpResponse
	if err := protojson.Unmarshal(result.Body.Bytes(), &got); err != nil ||
		!got.StepUpAt.AsTime().Equal(now) || !got.StepUpUntil.AsTime().Equal(now.Add(auth.StepUpLifetime)) {
		t.Fatal("invalid step-up response", err)
	}
	get := rpc(gulv2connect.AuthServiceGetSessionProcedure, &gulv2.AuthServiceGetSessionRequest{}, first.Token, "", origin, http.StatusOK)
	var current gulv2.AuthServiceGetSessionResponse
	if err := protojson.Unmarshal(get.Body.Bytes(), &current); err != nil || !current.GetSession().GetStepUpValid() {
		t.Fatal("get session omitted grant status", err)
	}
	listRoute := gulv2connect.AuthServiceListDeviceSessionsProcedure
	rpc(listRoute, &gulv2.ListDeviceSessionsRequest{}, first.Token, "", origin, http.StatusForbidden)
	list := rpc(listRoute, &gulv2.ListDeviceSessionsRequest{}, first.Token, first.CSRF, origin, http.StatusOK)
	var devices gulv2.ListDeviceSessionsResponse
	if err := protojson.Unmarshal(list.Body.Bytes(), &devices); err != nil || len(devices.Sessions) != 2 {
		t.Fatal("device audit response", err)
	}
	for _, secret := range []string{first.Token, first.CSRF, auth.SecretDigest(first.Token), first.Session.PrincipalRef,
		second.Token, second.CSRF, auth.SecretDigest(second.Token), second.Session.PrincipalRef} {
		if strings.Contains(list.Body.String(), secret) {
			t.Fatal("device audit exposed session secret or principal")
		}
	}
	revokeRoute := gulv2connect.AuthServiceRevokeDeviceSessionProcedure
	other := &gulv2.RevokeDeviceSessionRequest{SessionId: second.Session.SessionID}
	rpc(revokeRoute, other, first.Token, "", origin, http.StatusForbidden)
	if got := rpc(revokeRoute, other, first.Token, first.CSRF, origin, http.StatusOK).Header().Get("Set-Cookie"); got != "" {
		t.Fatal("other-device revocation cleared the current cookie")
	}
	rpc(listRoute, &gulv2.ListDeviceSessionsRequest{}, second.Token, second.CSRF, origin, http.StatusUnauthorized)
	wrong := []byte("incorrect password")
	for range 2 {
		rpc(gulv2connect.AuthServiceLoginProcedure, &gulv2.LoginRequest{Password: wrong}, "", "", origin, http.StatusUnauthorized)
		rpc(route, &gulv2.StepUpRequest{Password: wrong}, first.Token, first.CSRF, origin, http.StatusUnauthorized)
	}
	rpc(route, step, first.Token, first.CSRF, origin, http.StatusTooManyRequests)
	rpc(gulv2connect.AuthServiceLoginProcedure, &gulv2.LoginRequest{Password: []byte(password)}, "", "", origin, http.StatusTooManyRequests)
	self := rpc(revokeRoute, &gulv2.RevokeDeviceSessionRequest{SessionId: first.Session.SessionID}, first.Token, first.CSRF, origin, http.StatusOK)
	cookies := self.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != SessionCookie || cookies[0].MaxAge != -1 {
		t.Fatal("self-revocation did not clear its cookie")
	}
	rpc(listRoute, &gulv2.ListDeviceSessionsRequest{}, first.Token, first.CSRF, origin, http.StatusUnauthorized)
}
