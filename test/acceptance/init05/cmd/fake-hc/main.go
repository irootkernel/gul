// Command fake-hc is a minimal deterministic herdr-core JSON-RPC 2.0 Unix socket
// daemon supporting Mulgae's terminal provider protocol for INIT-05 (E27-T5) acceptance.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

type coreInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type terminalStatus struct {
	State string `json:"state"`
	Kind  string `json:"kind,omitempty"`
}

type terminal struct {
	Address    string            `json:"address"`
	Argv       []string          `json:"argv"`
	CWD        string            `json:"cwd"`
	State      string            `json:"state"`
	Labels     map[string]string `json:"labels"`
	PID        *uint32           `json:"pid,omitempty"`
	ExitCode   *int32            `json:"exit_code,omitempty"`
	Signal     *int32            `json:"signal,omitempty"`
	Reported   bool              `json:"reported"`
	Status     *terminalStatus   `json:"status,omitempty"`
	StatusMS   *uint64           `json:"status_ms,omitempty"`
	Turn       uint64            `json:"turn"`
	CreatedMS  uint64            `json:"created_ms"`
	FinishedMS *uint64           `json:"finished_ms,omitempty"`
	Screen     string            `json:"screen"`
}

type waitResult struct {
	Terminal string       `json:"terminal"`
	Ended    bool         `json:"ended"`
	Reason   string       `json:"reason"`
	Status   *string      `json:"status,omitempty"`
	Turn     uint64       `json:"turn"`
	ExitCode *int32       `json:"exit_code,omitempty"`
	Signal   *int32       `json:"signal,omitempty"`
	Children []waitResult `json:"children"`
}

type pane struct {
	term   terminal
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	done   chan struct{}
	sigMu  sync.Mutex
	reaped bool
}

func (p *pane) signal(sig syscall.Signal) {
	p.sigMu.Lock()
	defer p.sigMu.Unlock()
	if p.reaped || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Signal(sig)
}

type daemon struct {
	mu       sync.Mutex
	listener net.Listener
	panes    map[string]*pane
	next     int
}

type rpcReq struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func main() {
	if len(os.Args) != 2 || os.Args[1] != "serve" {
		os.Exit(2)
	}
	listener, err := net.Listen("unix", os.Getenv("HC_SOCKET"))
	if err != nil {
		panic(err)
	}
	d := &daemon{listener: listener, panes: make(map[string]*pane)}
	for {
		conn, err := listener.Accept()
		if err != nil {
			d.stopPanes()
			return
		}
		go d.handle(conn)
	}
}

func (d *daemon) handle(conn net.Conn) {
	defer conn.Close()
	var req rpcReq
	if json.NewDecoder(conn).Decode(&req) != nil {
		return
	}
	result, err := d.call(req)
	wire := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if err != nil {
		wire["error"] = map[string]any{"code": -32000, "message": err.Error(), "data": map[string]string{"kind": err.Error()}}
	} else {
		wire["result"] = result
	}
	_ = json.NewEncoder(conn).Encode(wire)
	if req.Method == "server.stop" {
		_ = d.listener.Close()
	}
}

func (d *daemon) call(req rpcReq) (any, error) {
	switch req.Method {
	case "hello":
		return map[string]any{
			"generation": 1,
			"version":    "0.1.0",
			"core":       coreInfo{ID: "hc", Name: "herdr-core"},
			"methods": []string{
				"hello", "server.status", "server.stop", "terminal.run", "terminal.list",
				"terminal.get", "terminal.kill", "terminal.rm", "terminal.read", "terminal.send", "terminal.wait",
			},
		}, nil
	case "server.status":
		return map[string]any{"version": "0.1.0", "pid": uint32(os.Getpid())}, nil
	case "server.stop":
		return map[string]any{"stopped": true}, nil
	case "terminal.run":
		var params struct {
			Argv   []string          `json:"argv"`
			CWD    string            `json:"cwd"`
			Labels map[string]string `json:"labels"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, err
		}
		return d.run(params.Argv, params.CWD, params.Labels)
	case "terminal.list":
		var params struct {
			All    bool              `json:"all"`
			Labels map[string]string `json:"labels"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, err
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		list := []terminal{}
		for _, p := range d.panes {
			ok := true
			for k, v := range params.Labels {
				ok = ok && p.term.Labels[k] == v
			}
			if ok && (params.All || p.term.State != "finished") {
				list = append(list, p.term)
			}
		}
		return map[string]any{"terminals": list}, nil
	}

	var params struct {
		Terminal string `json:"terminal"`
		Text     string `json:"text"`
		If       string `json:"if"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return nil, err
	}
	d.mu.Lock()
	p, ok := d.panes[params.Terminal]
	if !ok {
		d.mu.Unlock()
		return nil, fmt.Errorf("not_found")
	}
	term := p.term
	d.mu.Unlock()

	switch req.Method {
	case "terminal.get":
		return term, nil
	case "terminal.send":
		d.mu.Lock()
		if p.term.State == "finished" {
			d.mu.Unlock()
			return nil, fmt.Errorf("finished")
		}
		if params.If == "idle" && (p.term.Status == nil || p.term.Status.State != "idle") {
			d.mu.Unlock()
			return nil, fmt.Errorf("status_mismatch")
		}
		now := uint64(time.Now().UnixMilli())
		p.term.Status = &terminalStatus{State: "working"}
		p.term.StatusMS = &now
		nextTurn := p.term.Turn + 1
		d.mu.Unlock()
		if _, err := fmt.Fprintln(p.stdin, params.Text); err != nil {
			return nil, err
		}
		return map[string]any{"turn": nextTurn}, nil
	case "terminal.wait":
		select {
		case <-p.done:
		case <-time.After(15 * time.Millisecond):
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		term = p.term
		reason := "timeout"
		var status *string
		ended := term.State == "finished"
		if ended {
			reason = "exit"
		} else if term.Status != nil && term.Status.State != "working" {
			reason, status = "status", &term.Status.State
		}
		return waitResult{
			Terminal: term.Address, Ended: ended, Reason: reason, Status: status,
			Turn: term.Turn, ExitCode: term.ExitCode, Signal: term.Signal, Children: []waitResult{},
		}, nil
	case "terminal.kill":
		p.signal(syscall.SIGHUP)
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
			p.signal(syscall.SIGKILL)
			<-p.done
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		return p.term, nil
	case "terminal.rm":
		if term.State != "finished" {
			return nil, fmt.Errorf("live")
		}
		d.mu.Lock()
		delete(d.panes, term.Address)
		d.mu.Unlock()
		return map[string]any{"removed": term.Address}, nil
	case "terminal.read":
		return map[string]any{"text": term.Screen, "complete": true, "how": "terminal"}, nil
	default:
		return nil, fmt.Errorf("unsupported method %s", req.Method)
	}
}

func (d *daemon) run(argv []string, cwd string, labels map[string]string) (terminal, error) {
	if len(argv) == 0 {
		return terminal{}, fmt.Errorf("missing argv")
	}
	d.mu.Lock()
	d.next++
	id := "e27-" + strconv.Itoa(d.next)
	d.mu.Unlock()

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "HC_TERMINAL_ID="+id)
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	master, slave, err := openPTY()
	if err != nil {
		return terminal{}, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	started := uint64(time.Now().UnixMilli())
	err = cmd.Start()
	_ = slave.Close()
	if err != nil {
		_ = master.Close()
		return terminal{}, err
	}
	d.mu.Lock()
	pid := uint32(cmd.Process.Pid)
	term := terminal{Address: id, Argv: argv, CWD: cwd, State: "running", Labels: labels, PID: &pid, CreatedMS: started}
	p := &pane{term: term, cmd: cmd, stdin: master, done: make(chan struct{})}
	d.panes[id] = p
	d.mu.Unlock()

	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		defer master.Close()
		scanner := bufio.NewScanner(master)
		scanner.Buffer(make([]byte, 4096), 4<<20)
		for scanner.Scan() {
			d.ingest(p, scanner.Text())
		}
	}()
	go func() {
		_ = cmd.Wait()
		p.sigMu.Lock()
		p.reaped = true
		p.sigMu.Unlock()
		<-outDone
		d.mu.Lock()
		defer d.mu.Unlock()
		p.term.State, p.term.PID = "finished", nil
		if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && st.Signaled() {
			sig := int32(st.Signal())
			p.term.Signal = &sig
		} else {
			exit := int32(cmd.ProcessState.ExitCode())
			p.term.ExitCode = &exit
		}
		now := uint64(time.Now().UnixMilli())
		p.term.FinishedMS = &now
		close(p.done)
	}()
	return term, nil
}

func (d *daemon) ingest(p *pane, line string) {
	if rest, ok := strings.CutPrefix(line, "E27_BARRIER "); ok {
		parts := strings.SplitN(rest, " ", 2)
		if len(parts) == 2 {
			entered, release := parts[0], parts[1]
			go func() {
				_ = os.WriteFile(entered, []byte("entered\n"), 0o600)
				deadline := time.Now().Add(90 * time.Second)
				for time.Now().Before(deadline) {
					if _, err := os.Stat(release); err == nil {
						break
					}
					select {
					case <-p.done:
						return
					case <-time.After(25 * time.Millisecond):
					}
				}
				_, _ = fmt.Fprintln(p.stdin, "go")
			}()
		}
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var st terminalStatus
	switch line {
	case "MULGAE_FIXTURE_IDLE":
		st.State = "idle"
	case "MULGAE_FIXTURE_WORKING":
		st.State = "working"
	case "MULGAE_FIXTURE_DONE":
		st.State = "done"
		p.term.Turn++
	case "MULGAE_FIXTURE_BLOCKED_AUTH":
		st.State, st.Kind = "blocked", "auth"
	case "MULGAE_FIXTURE_ERROR":
		st.State = "error"
	default:
		p.term.Screen += line + "\n"
		return
	}
	now := uint64(time.Now().UnixMilli())
	p.term.Reported, p.term.Status, p.term.StatusMS = true, &st, &now
}

func (d *daemon) stopPanes() {
	d.mu.Lock()
	panes := make([]*pane, 0, len(d.panes))
	for _, p := range d.panes {
		panes = append(panes, p)
	}
	d.mu.Unlock()
	for _, p := range panes {
		p.signal(syscall.SIGKILL)
	}
	for _, p := range panes {
		<-p.done
	}
}

func openPTY() (*os.File, *os.File, error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	master := os.NewFile(uintptr(fd), "e27-pty")
	fail := func(err error) (*os.File, *os.File, error) {
		_ = master.Close()
		return nil, nil, err
	}
	for _, req := range []uintptr{unix.TIOCPTYGRANT, unix.TIOCPTYUNLK} {
		if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, 0); errno != 0 {
			return fail(errno)
		}
	}
	var name [128]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); errno != 0 {
		return fail(errno)
	}
	path, _, _ := strings.Cut(string(name[:]), "\x00")
	slaveFD, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(err)
	}
	return master, os.NewFile(uintptr(slaveFD), path), nil
}
