// This private stdin driver injects a generated-v2 fixture. It is never linked
// into the production command and exposes no fixture controls over HTTP.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/rootkernel/gul/test/acceptance/v2fixture"
)

type command struct {
	Action     string
	Run        string
	Kind       string
	Text       string
	Workspace  string
	Secret     bool
	Enabled    bool
	Turns      int
	PrivateKey []byte
	Auth       []byte
	PushStatus int
}

func main() {
	if os.Getenv("GUL_RUN_V2_ACCEPTANCE") != "1" {
		panic("v2 acceptance requires explicit isolated fixture opt-in")
	}
	if len(os.Args) != 5 && len(os.Args) != 6 {
		panic("usage: v2-acceptance DATA WORKSPACE PROVIDER_HOME PORT [TAILNET_HOST]")
	}
	port, err := strconv.Atoi(os.Args[4])
	if err != nil {
		panic(err)
	}
	f, err := v2fixture.New(os.Args[1], os.Args[2], os.Args[3], port)
	if err != nil {
		panic(err)
	}
	if len(os.Args) == 6 {
		f.TailnetHost = os.Args[5]
	}
	ctx := context.Background()
	if err = f.Start(ctx); err != nil {
		panic(err)
	}
	defer func() {
		stop, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := f.Stop(stop); err != nil {
			panic(err)
		}
	}()
	out := json.NewEncoder(os.Stdout)
	out.Encode(map[string]any{"ready": true, "origin": f.Host.Origin()})
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 2<<20)
	for scanner.Scan() {
		var q command
		err = json.Unmarshal(scanner.Bytes(), &q)
		if err == nil {
			switch q.Action {
			case "initialize":
				_, err = f.Initialize(ctx)
			case "register-secondary-workspace":
				secondary, registerErr := f.RegisterSecondaryWorkspace(ctx)
				reply := map[string]any{"ok": registerErr == nil, "workspace_id": secondary.ID}
				if registerErr != nil {
					reply["error"] = registerErr.Error()
				}
				out.Encode(reply)
				continue
			case "card":
				err = f.Provider.OpenCard(q.Run, q.Kind, q.Secret)
			case "complete":
				err = f.Provider.Complete(q.Run, q.Text)
			case "history":
				err = f.Provider.AppendHistory(q.Run, q.Turns, q.Text)
			case "prompt-artifact":
				cursor, appendErr := f.Provider.AppendPromptArtifact(q.Run, q.Text)
				if appendErr == nil {
					out.Encode(map[string]any{"ok": true, "cursor": cursor})
					continue
				}
				err = appendErr
			case "workspace-change":
				err = f.Provider.WorkspaceChanged(q.Run)
			case "workspace-recency-unavailable":
				f.SetWorkspaceRecencyUnavailable(q.Enabled)
			case "workspace-hidden":
				err = f.SetWorkspaceHidden(ctx, q.Workspace, q.Enabled)
			case "fault":
				err = f.Provider.SetFault(q.Run, q.Kind, q.Enabled)
			case "lose":
				f.Provider.LoseNext(q.Kind)
			case "restart":
				err = f.Restart(ctx)
			case "push-outcomes":
				outcomes, e := f.PushOutcomes(ctx)
				if e != nil {
					out.Encode(map[string]any{"ok": false, "error": "fixture push evidence unavailable"})
				} else {
					out.Encode(map[string]any{"ok": true, "outcomes": outcomes})
				}
				continue
			case "push-receiver":
				err = f.Push.Receiver(q.PrivateKey, q.Auth)
				clear(q.PrivateKey)
				clear(q.Auth)
			case "push-status":
				err = f.Push.SetStatus(q.PushStatus)
			case "stats":
			case "stop":
				return
			default:
				err = errors.New("unknown fixture control")
			}
		}
		if err != nil {
			out.Encode(map[string]any{"ok": false, "error": err.Error()})
		} else {
			out.Encode(map[string]any{"ok": true, "runs": f.Provider.IDs(), "stats": f.Provider.Stats(), "push": f.Push.State(), "sourceFinalUnixMillis": f.Provider.LatestFinalTime(q.Run).UnixMilli()})
		}
	}
	if err = scanner.Err(); err != nil {
		panic(err)
	}
}
