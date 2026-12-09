package router

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestObserverReadInvoke(t *testing.T) {
	haepari := func(op string, edit func(*Input)) Input {
		in := Input{Request: Request{Tool: domain.ToolHaepari, Operation: op,
			Arguments: Arguments{Params: map[string]string{"id": "job-1"}, Query: map[string]string{"limit": "100"}}}}
		if edit != nil {
			edit(&in)
		}
		return in
	}
	mulgae := func(op string, edit func(*Input)) Input {
		in := Input{Request: Request{Tool: domain.ToolMulgae, Operation: op, Workspace: "ws", CLI: &clirunner.ReadParams{Limit: 20}}}
		if edit != nil {
			edit(&in)
		}
		return in
	}
	for _, op := range contracts.HaepariObserverReads {
		if !ObserverReadInvoke(haepari(op, nil)) {
			t.Errorf("Haepari %s is not an observer read", op)
		}
	}
	for _, op := range contracts.MulgaeReadIDs() {
		if !ObserverReadInvoke(mulgae(op, nil)) {
			t.Errorf("Mulgae %s is not an observer read", op)
		}
	}
	stream := io.NopCloser(strings.NewReader("x"))
	for name, in := range map[string]Input{
		"changes.wait":           haepari("changes.wait", nil),
		"unknown operation":      haepari("submit", nil),
		"empty operation":        haepari("", nil),
		"Haepari workspace":      haepari("jobs.list", func(in *Input) { in.Workspace = "ws" }),
		"Haepari worktree":       haepari("jobs.list", func(in *Input) { in.WorktreeRef = "aq:git:worktree:" + strings.Repeat("a", 64) }),
		"Haepari cli":            haepari("jobs.list", func(in *Input) { in.CLI = &clirunner.ReadParams{} }),
		"Haepari plan":           haepari("jobs.list", func(in *Input) { in.Plan = &Arguments{} }),
		"Haepari confirmed":      haepari("jobs.list", func(in *Input) { in.Confirmed = true }),
		"Haepari confirmation":   haepari("jobs.list", func(in *Input) { in.Confirmation = "c" }),
		"Haepari recover":        haepari("jobs.list", func(in *Input) { in.Recover = true }),
		"Haepari key":            haepari("jobs.list", func(in *Input) { in.Key = "k" }),
		"Haepari body":           haepari("jobs.list", func(in *Input) { in.Arguments.Body = json.RawMessage(`{}`) }),
		"Haepari headers":        haepari("jobs.list", func(in *Input) { in.Arguments.Headers = map[string]string{"x": "y"} }),
		"Haepari stream":         haepari("jobs.list", func(in *Input) { in.Stream = stream }),
		"Mulgae without project": mulgae("runs list", func(in *Input) { in.Workspace = "" }),
		"Mulgae worktree":        mulgae("runs list", func(in *Input) { in.WorktreeRef = "aq:git:worktree:" + strings.Repeat("a", 64) }),
		"Mulgae plan":            mulgae("runs list", func(in *Input) { in.Plan = &Arguments{} }),
		"Mulgae confirmed":       mulgae("runs list", func(in *Input) { in.Confirmed = true }),
		"Mulgae confirmation":    mulgae("runs list", func(in *Input) { in.Confirmation = "c" }),
		"Mulgae recover":         mulgae("runs list", func(in *Input) { in.Recover = true }),
		"Mulgae key":             mulgae("runs list", func(in *Input) { in.Key = "k" }),
		"Mulgae stream":          mulgae("runs list", func(in *Input) { in.Stream = stream }),
		"Mulgae params":          mulgae("runs list", func(in *Input) { in.Arguments.Params = map[string]string{"id": "x"} }),
		"Mulgae query":           mulgae("runs list", func(in *Input) { in.Arguments.Query = map[string]string{"limit": "1"} }),
		"Mulgae body":            mulgae("runs list", func(in *Input) { in.Arguments.Body = json.RawMessage(`{}`) }),
		"Mulgae unknown":         mulgae("review", nil),
		"Mulgae empty operation": mulgae("", nil),
		"Podway":                 {Request: Request{Tool: domain.ToolPodway, Operation: "archive list", Workspace: "ws"}},
		"Gaori":                  {Request: Request{Tool: domain.ToolGaori, Operation: "runs list", Workspace: "ws"}},
		"Sanho":                  {Request: Request{Tool: domain.ToolSanho, Operation: "status", Workspace: "ws"}},
		"Gaebokchi":              {Request: Request{Tool: domain.ToolGaebokchi, Operation: "snapshot"}},
		"Haeryong":               {Request: Request{Tool: domain.ToolHaeryong, Operation: "jobs.list"}},
	} {
		if ObserverReadInvoke(in) {
			t.Errorf("%s classified as an observer read", name)
		}
	}
}
