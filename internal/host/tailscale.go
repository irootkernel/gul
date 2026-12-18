package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	neturl "net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/deployment"
)

// TailscaleInspector invokes only read-only status commands. Serve status JSON
// is the complete native ServeConfig; its Services and Foreground fields are
// checked by the closed deployment validator, not inferred from capabilities.
type TailscaleInspector struct {
	HostPort     string
	LoopbackPort uint16
}

var ErrTailscaleUnavailable = errors.New("Tailscale read-only inspection is unavailable")
var errServeOutputTooLarge = errors.Join(errUnsafeServe, errors.New("Tailscale status exceeds its bound"))

type boundedOutput struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buffer.Len() {
		b.overflow = true
		return 0, errServeOutputTooLarge
	}
	return b.buffer.Write(p)
}
func nativeStatus(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "tailscale", args...)
	cmd.WaitDelay = time.Second
	output := &boundedOutput{limit: 1 << 20}
	cmd.Stdout = output
	cmd.Stderr = io.Discard
	if cmd.Run() != nil {
		if output.overflow {
			return nil, errServeOutputTooLarge
		}
		return nil, ErrTailscaleUnavailable
	}
	return output.buffer.Bytes(), nil
}
func (i TailscaleInspector) Inspect(ctx context.Context) (ServeEvidence, error) {
	return i.inspect(ctx, nativeStatus)
}
func (i TailscaleInspector) inspect(ctx context.Context, read func(context.Context, ...string) ([]byte, error)) (ServeEvidence, error) {
	var host string
	if i.HostPort != "" {
		var err error
		host, _, err = net.SplitHostPort(i.HostPort)
		if err != nil {
			return ServeEvidence{}, err
		}
	} else if i.LoopbackPort == 0 {
		return ServeEvidence{}, errors.New("Tailscale inspection requires host port or loopback port")
	}
	version, err := read(ctx, "version", "--daemon", "--json")
	if err != nil {
		return ServeEvidence{}, err
	}
	if !completeServeVersion(version) {
		return ServeEvidence{}, errors.Join(errUnsafeServe, errors.New("Tailscale CLI and daemon Serve snapshot versions are unverified; remote access blocked"))
	}
	var nodeAddresses []netip.Addr
	if i.HostPort != "" {
		node, err := read(ctx, "status", "--json")
		if err != nil {
			return ServeEvidence{}, err
		}
		identity, err := deployment.InspectTailscaleStatus(node, host)
		if err != nil {
			return ServeEvidence{}, errors.Join(errUnsafeServe, errors.New("Tailscale node does not match the configured remote endpoint"))
		}
		if len(identity.Addresses) == 0 {
			return ServeEvidence{}, errors.Join(errUnsafeServe, errors.New("Tailscale node addresses are missing"))
		}
		for _, address := range identity.Addresses {
			if !address.IsValid() || address.IsUnspecified() || address.Zone() != "" {
				return ServeEvidence{}, errors.Join(errUnsafeServe, errors.New("Tailscale node address is invalid"))
			}
		}
		nodeAddresses = identity.Addresses
	}
	status, err := read(ctx, "serve", "status", "--json")
	if err != nil {
		return ServeEvidence{}, err
	}
	var qualified struct {
		Version string `json:"majorMinorPatch"`
	}
	// completeServeVersion already checked the entire version identity.
	_ = json.Unmarshal(version, &qualified)
	return ServeEvidence{Status: status, Complete: true, NodeAddresses: nodeAddresses, Version: qualified.Version}, nil
}

// Inspected 1.102.4 and 1.104.2 sources marshal the complete ServeConfig.
// Admit the required minimum with coherent CLI/daemon identities; closed route
// decoding rejects unknown shapes. JSON cannot detect fields omitted by a
// future, uninspected implementation (see REQ-NET-004 Current State).
func completeServeVersion(data []byte) bool {
	if len(data) == 0 || len(data) > 1<<20 {
		return false
	}
	var version struct {
		MajorMinorPatch string `json:"majorMinorPatch"`
		GitCommit       string `json:"gitCommit"`
		Long            string `json:"long"`
		DaemonLong      string `json:"daemonLong"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if d.Decode(&version) != nil || d.Decode(new(any)) != io.EOF {
		return false
	}
	parts := strings.Split(version.MajorMinorPatch, ".")
	if len(parts) != 3 {
		return false
	}
	var numbers [3]uint64
	for index, part := range parts {
		number, err := strconv.ParseUint(part, 10, 32)
		if err != nil || strconv.FormatUint(number, 10) != part {
			return false
		}
		numbers[index] = number
	}
	if numbers[0] < 1 || (numbers[0] == 1 && (numbers[1] < 102 || (numbers[1] == 102 && numbers[2] < 4))) {
		return false
	}
	if !lowerHex(version.GitCommit, 40) || version.Long != version.DaemonLong {
		return false
	}
	prefix := version.MajorMinorPatch + "-t" + version.GitCommit[:9] + "-g"
	if !strings.HasPrefix(version.Long, prefix) {
		return false
	}
	return lowerHex(strings.TrimPrefix(version.Long, prefix), 9)
}

func lowerHex(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, char := range value {
		if !(char >= '0' && char <= '9') && !(char >= 'a' && char <= 'f') {
			return false
		}
	}
	return true
}

// TailnetDiagnostic describes the result of inspecting live Tailscale Serve
// for either an enabled remote endpoint or disabled-mode stale-Serve detection.
type TailnetDiagnostic struct {
	TailscaleVersion string
	Status           string // "verified", "disabled_clean", "failed", "not_tested"
	Reason           string
	Err              error
}

// CheckTailnet refreshes diagnostics independently of the request admission
// snapshot. It neither mints native setup authority nor changes Serve.
func CheckTailnet(ctx context.Context, root, hostPort string) error {
	return checkTailnet(ctx, root, hostPort, TailscaleInspector{HostPort: hostPort})
}

// CheckTailnetState runs live Serve inspection regardless of whether hostPort is
// empty so stale Serve or wrong-upstream exposure is caught even when remote
// access is OFF.
func CheckTailnetState(ctx context.Context, root, hostPort string, loopbackPort uint16) TailnetDiagnostic {
	return checkTailnetState(ctx, root, hostPort, loopbackPort, TailscaleInspector{HostPort: hostPort, LoopbackPort: loopbackPort})
}

func checkTailnet(ctx context.Context, root, hostPort string, inspector ServeInspector) error {
	res := checkTailnetState(ctx, root, hostPort, 0, inspector)
	return res.Err
}

func checkTailnetState(ctx context.Context, root, hostPort string, loopbackPort uint16, inspector ServeInspector) TailnetDiagnostic {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	view, err := Verify(ctx, root)
	if err != nil {
		return TailnetDiagnostic{Status: "failed", Reason: "local_delivery_unverified", Err: err}
	}
	u, err := neturl.Parse(view.Origin)
	if err != nil {
		return TailnetDiagnostic{Status: "failed", Reason: "local_delivery_unverified", Err: err}
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil {
		return TailnetDiagnostic{Status: "failed", Reason: "local_delivery_unverified", Err: err}
	}
	if loopbackPort == 0 {
		loopbackPort = uint16(port)
	}
	evidence, err := inspector.Inspect(ctx)
	if err != nil {
		if hostPort == "" && errors.Is(err, ErrTailscaleUnavailable) {
			return TailnetDiagnostic{Status: "not_tested", Reason: "tailscale_unavailable"}
		}
		reason := classifyServeReason(err)
		return TailnetDiagnostic{TailscaleVersion: evidence.Version, Status: "failed", Reason: reason, Err: err}
	}
	if hostPort == "" {
		if invalid := deployment.ValidateServeDisabled(evidence.Status, uint16(port), loopbackPort); invalid != nil {
			return TailnetDiagnostic{
				TailscaleVersion: evidence.Version,
				Status:           "failed",
				Reason:           deployment.ServeFailureReason(invalid),
				Err:              errors.Join(errUnsafeServe, invalid),
			}
		}
		return TailnetDiagnostic{TailscaleVersion: evidence.Version, Status: "disabled_clean", Reason: "disabled_clean"}
	}
	if invalid := deployment.ValidateServeStatus(evidence.Status, deployment.ServeExpectation{
		HostPort: hostPort, LoopbackPort: uint16(port), NodeAddresses: evidence.NodeAddresses,
		Authenticated: true, LocalCertificateVerified: true, NoServiceRoutesVerified: evidence.Complete,
	}); invalid != nil {
		return TailnetDiagnostic{
			TailscaleVersion: evidence.Version,
			Status:           "failed",
			Reason:           deployment.ServeFailureReason(invalid),
			Err:              invalid,
		}
	}
	return TailnetDiagnostic{TailscaleVersion: evidence.Version, Status: "verified", Reason: "verified"}
}
