package clirunner

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

type podwayDAGIdentity struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Location  string `json:"session_location"`
	Detail    struct {
		Definition string `json:"definition_digest"`
		Projection string `json:"projection_digest"`
		Encoding   string `json:"encoding"`
		Scope      struct {
			Kind       string `json:"kind"`
			Group      string `json:"group_execution_id"`
			Definition string `json:"definition_digest"`
		} `json:"scope"`
	} `json:"detail"`
}

type podwayDAGPage struct {
	podwayDAGIdentity
	Revision  *uint64         `json:"session_revision"`
	Total     *uint64         `json:"total"`
	Offset    *uint64         `json:"offset"`
	Size      *uint64         `json:"size"`
	Unit      string          `json:"unit"`
	Data      string          `json:"data"`
	Truncated *bool           `json:"truncated"`
	Token     json.RawMessage `json:"next_page_token"`
}

var podwayPageToken = regexp.MustCompile(`^sha256:[0-9a-f]{64}:[0-9a-f]{16}$`)

func (t *Tool) readPodwayDAG(ctx context.Context, call invocation, params ReadParams, retry bool) readCompletion {
	for restart := 0; ; restart++ {
		completed := t.collectPodwayDAG(ctx, call, params, retry)
		failure, failed := completed.result.Failure()
		if completed.err != nil || !failed || failure.Code != "HISTORY_PAGE_TOKEN_STALE" || restart == 1 {
			return completed
		}
	}
}

func (t *Tool) collectPodwayDAG(ctx context.Context, call invocation, params ReadParams, retry bool) readCompletion {
	var graph strings.Builder
	var first podwayDAGIdentity
	var firstRevision, firstTotal, offset uint64
	location := "current"
	if params.Archived {
		location = "archived"
	}
	next := call
	seenTokens := map[string]bool{}
	for {
		completed := t.read(ctx, next, retry)
		if _, failed := completed.result.Failure(); failed || completed.err != nil {
			return completed
		}
		invalid := func() readCompletion {
			return readCompletion{stderr: completed.stderr, err: fmt.Errorf("%w: invalid Podway DAG page", contracts.ErrIncompatible)}
		}

		var page podwayDAGPage
		var envelope struct {
			UUID string `json:"uuid"`
		}
		if json.Unmarshal(completed.result.LocalData(), &page) != nil ||
			json.Unmarshal(completed.result.LocalWorkspace(), &envelope) != nil ||
			page.Workspace != envelope.UUID || page.Session != params.SessionID || page.Location != location ||
			page.Revision == nil || page.Total == nil || page.Offset == nil || page.Size == nil || page.Truncated == nil ||
			page.Detail.Definition != params.DefinitionDigest || page.Detail.Encoding != "canonical_json" {
			return invalid()
		}
		scope := page.Detail.Scope
		if params.ExecutionID == "" && (scope.Kind != "base" || scope.Group != "" || scope.Definition != "") ||
			params.ExecutionID != "" && (scope.Kind != "group" || scope.Group != params.ExecutionID || scope.Definition != params.DefinitionDigest) {
			return invalid()
		}
		// Workspace sequence can advance on unrelated work between pages.
		if offset == 0 {
			first, firstRevision, firstTotal = page.podwayDAGIdentity, *page.Revision, *page.Total
		} else if page.podwayDAGIdentity != first || *page.Revision != firstRevision || *page.Total != firstTotal {
			return invalid()
		}
		if *page.Offset != offset || offset > *page.Total || *page.Size == 0 || *page.Size > 262144 ||
			*page.Size > *page.Total-offset || page.Unit != "unicode_scalar" ||
			uint64(utf8.RuneCountInString(page.Data)) != *page.Size {
			return invalid()
		}
		if len(page.Data) > t.runner.stdoutLimit-graph.Len() {
			return readCompletion{stderr: completed.stderr, err: &OutputOverflow{Limit: t.runner.stdoutLimit}}
		}
		graph.WriteString(page.Data)
		offset += *page.Size
		if offset == *page.Total {
			if *page.Truncated || string(page.Token) != "null" ||
				contracts.RawDigest([]byte(graph.String())) != page.Detail.Projection {
				return invalid()
			}
			if err := ctx.Err(); err != nil {
				return readCompletion{stderr: completed.stderr, err: interrupted(err)}
			}
			completed.result, completed.err = completed.result.WithPodwayDAGGraph([]byte(graph.String()))
			return completed
		}
		var token string
		if !*page.Truncated || json.Unmarshal(page.Token, &token) != nil || !podwayPageToken.MatchString(token) || seenTokens[token] {
			return invalid()
		}
		seenTokens[token] = true
		// readArgv rejects caller-provided DAG cursors. Only validated
		// producer continuations can enter here, before --json and --worktree.
		next.argv = slices.Insert(slices.Clone(call.argv), slices.Index(call.argv, "--json"), "--page-token", token)
	}
}
