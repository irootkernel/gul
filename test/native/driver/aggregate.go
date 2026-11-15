package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2/dolgoraev2connect"
)

const nativePolicyName = "gul-native-gate-b"

// This is an independent provider observation, never a functional Gul fallback.
// It runs once after Gul creates the first session in a fresh private workspace.
func (r *runner) observeAcceptedPolicy() { _ = r.nativePolicyOracle("") }

// Reuse the public Root/carrier/socket oracle after members have been allocated.
func (r *runner) nativePolicyOracle(rootID string) *publicationOracle {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	list := exec.CommandContext(ctx, r.input.Images["h3"].Path, "run", "list", "--workspace", r.input.Workspace)
	list.Env = gulEnvironment(os.Environ())
	list.Dir = r.input.Workspace
	body, err := list.Output()
	must(err)
	defer clear(body)
	var observed struct {
		OK   bool `json:"ok"`
		Data struct {
			Items []struct {
				RunID       string `json:"run_id"`
				WorkspaceID string `json:"workspace_id"`
				Controller  struct {
					ID         string `json:"controller_id"`
					Generation uint64 `json:"generation"`
				} `json:"controller"`
			} `json:"items"`
		} `json:"data"`
	}
	must(json.Unmarshal(body, &observed))
	if rootID != "" {
		for _, item := range observed.Data.Items {
			if item.RunID == rootID {
				observed.Data.Items = observed.Data.Items[:0]
				observed.Data.Items = append(observed.Data.Items, item)
				break
			}
		}
	}
	if !observed.OK || len(observed.Data.Items) != 1 || (rootID != "" && observed.Data.Items[0].RunID != rootID) {
		panic("sole accepted first native Run was not observed")
	}
	run := observed.Data.Items[0]
	carriers, err := filepath.Glob(filepath.Join(r.input.Home, ".dolgorae", "controller-carriers", "gul", "*", run.Controller.ID+".json"))
	must(err)
	if len(carriers) != 1 || run.RunID == "" || run.WorkspaceID == "" || run.Controller.ID == "" || run.Controller.Generation == 0 {
		panic("accepted native Controller reference was not unique")
	}
	carrier := carriers[0]
	info, err := os.Lstat(carrier)
	must(err)
	physical, err := filepath.EvalSymlinks(carrier)
	must(err)
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || physical != carrier || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 || info.Size() > 4096 {
		panic("native policy oracle carrier refused")
	}
	credential, err := os.ReadFile(carrier)
	must(err)
	defer clear(credential)
	var launch struct {
		Intent *struct {
			UseCase string `json:"use_case"`
			Policy  string `json:"specialist_policy_name"`
		} `json:"orchestration_launch"`
	}
	must(json.Unmarshal(credential, &launch))
	after, err := os.Lstat(carrier)
	must(err)
	if !os.SameFile(info, after) || launch.Intent == nil || launch.Intent.UseCase != "dolgorae_orchestrated_session" || launch.Intent.Policy != nativePolicyName {
		panic("native Controller lacks the approved launch intent")
	}
	sockets, err := filepath.Glob(filepath.Join(r.input.Home, "Library", "Caches", "Gul", "runtime", "g-*", "rpc.sock"))
	must(err)
	if len(sockets) != 1 {
		panic("sole Gul-owned native gateway socket was not observed")
	}
	socket := sockets[0]
	socketInfo, err := os.Lstat(socket)
	must(err)
	physical, err = filepath.EvalSymlinks(socket)
	must(err)
	sstat, ok := socketInfo.Sys().(*syscall.Stat_t)
	if !ok || physical != socket || socketInfo.Mode()&os.ModeSocket == 0 || socketInfo.Mode().Perm() != 0600 || sstat.Uid != uint32(os.Getuid()) {
		panic("native policy oracle socket refused")
	}
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	transport := &http.Transport{Protocols: protocols, MaxConnsPerHost: 1, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		current, err := os.Lstat(socket)
		if err != nil || !os.SameFile(socketInfo, current) {
			return nil, errors.New("native policy oracle socket changed")
		}
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	httpClient := &http.Client{Transport: transport, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("native oracle redirect refused") }}
	client := dolgoraev2connect.NewOrchestrationServiceClient(httpClient,
		"http://localhost", connect.WithGRPC(), connect.WithReadMaxBytes(8<<20), connect.WithSendMaxBytes(8<<20))
	request := &pb.GetOrchestratedSessionRequest{
		Context:    &pb.RequestContext{ProtocolVersion: 2, ClientRequestId: uuid.NewString(), ClientInstanceId: uuid.NewString()},
		RootRun:    &pb.RunRef{RunId: run.RunID, Workspace: &pb.WorkspaceRef{AbsolutePath: r.input.Workspace, ExpectedWorkspaceId: run.WorkspaceID}},
		Controller: &pb.ControllerCarrierRef{AbsoluteFilePath: carrier, ExpectedControllerId: run.Controller.ID, ExpectedControllerGeneration: run.Controller.Generation},
	}
	response, err := client.GetOrchestratedSession(ctx, connect.NewRequest(request))
	must(err)
	session := response.Msg.GetSession()
	if response.Msg.GetContext().GetProtocolVersion() != 2 || response.Msg.GetContext().GetServerInstanceId() == "" ||
		session.GetSpecialistPolicyName() != nativePolicyName || session.GetPrimaryRun().GetRunId() != run.RunID ||
		session.GetPrimaryRun().GetWorkspace().GetExpectedWorkspaceId() != run.WorkspaceID ||
		session.GetPrimaryRun().GetWorkspace().GetAbsolutePath() != r.input.Workspace || session.GetAggregateRevision() == 0 {
		panic("accepted native aggregate policy or root differs from approval")
	}
	r.record("provider-oracle-accepted-policy", response.Msg)
	return &publicationOracle{http: httpClient, root: request.RootRun, controller: request.Controller}
}
