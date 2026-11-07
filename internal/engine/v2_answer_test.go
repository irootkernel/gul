package engine

import (
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
)

func TestV2AnswerDecisionsQuestionsPermissionAndNativeSize(t *testing.T) {
	base := provider.CardDetail{Supported: true, Status: "pending", MaximumResponseBytes: 65536, Decisions: []string{"accept_once", "decline", "cancel"}}
	for _, kind := range []string{"command", "file"} {
		for _, decision := range []string{"accept_once", "decline", "cancel"} {
			card := base
			card.Kind = kind
			a, err := answerForCard(card, ResolveInteractionInput{Decision: decision})
			if err != nil || a.Decision == 0 || len(a.Answers) != 0 || a.ProtectedInput != nil {
				t.Fatal("typed approval decision", kind, decision, err)
			}
		}
	}
	permission := base
	permission.Kind = "permission"
	permission.Permission = &provider.PermissionCard{RequestedPermissions: []string{"network", "files"}}
	a, err := answerForCard(permission, ResolveInteractionInput{Decision: "accept_once", GrantedPermissions: []string{"network"}})
	if err != nil || len(a.GrantedPermissions) != 1 || a.GrantedPermissions[0] != "network" {
		t.Fatal("permission subset", err)
	}
	for _, in := range []ResolveInteractionInput{{Decision: "accept_once", GrantedPermissions: []string{"unknown"}}, {Decision: "accept_once", GrantedPermissions: []string{"network", "network"}}, {Decision: "decline", GrantedPermissions: []string{"network"}}} {
		if _, err := answerForCard(permission, in); err == nil {
			t.Fatal("invalid permission response admitted")
		}
	}
	question := provider.InteractionQuestionCard{ID: "q", Question: "Choose", AllowsOther: true, Options: []provider.InteractionOptionCard{{Label: "yes"}, {Label: "no"}}}
	card := base
	card.Kind = "input"
	card.Decisions = nil
	card.UserInput = &provider.UserInputCard{Questions: []provider.InteractionQuestionCard{question}}
	in := ResolveInteractionInput{Decision: "answer", Answers: []QuestionAnswerInput{{QuestionID: "q", Answers: []string{"yes", "other"}}}}
	a, err = answerForCard(card, in)
	if err != nil || a.Decision != pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE || len(a.Answers) != 1 || len(a.Answers[0].SelectedLabels) != 1 || a.Answers[0].GetText() != "other" || a.ProtectedInput != nil {
		t.Fatal("typed input shape", err)
	}
	card.Kind = "mcp"
	card.Decisions = base.Decisions
	card.UserInput = nil
	card.McpElicitation = &provider.McpElicitationCard{Questions: []provider.InteractionQuestionCard{question}}
	if _, err = answerForCard(card, in); err == nil {
		t.Fatal("MCP accepted multiple answers")
	}
	in.Answers[0].Answers = []string{"yes"}
	in.Decision = "accept_once"
	if _, err = answerForCard(card, in); err != nil {
		t.Fatal("valid MCP choice refused", err)
	}
	for _, invalid := range []ResolveInteractionInput{{Decision: "accept_once"}, {Decision: "accept_once", Answers: []QuestionAnswerInput{{QuestionID: "wrong", Answers: []string{"yes"}}}}, {Decision: "decline", Answers: in.Answers}, {Decision: "accept_once", Answers: []QuestionAnswerInput{{QuestionID: "q", Answers: []string{"yes", "yes"}}}}} {
		if _, err = answerForCard(card, invalid); err == nil {
			t.Fatal("invalid question response admitted")
		}
	}
	// Independent fixed-H3 user-input JSON shape. Its expansion, not raw text
	// length or protobuf size alone, owns the 64 KiB response bound.
	card.Kind = "input"
	card.Decisions = nil
	card.McpElicitation = nil
	card.UserInput = &provider.UserInputCard{Questions: []provider.InteractionQuestionCard{{ID: "q", Question: "Value", IsSecret: true}}}
	card.ContainsProtectedInput = true
	overhead := len(`{"answers":{"q":{"answers":[""]}}}`)
	for _, delta := range []int{-1, 0, 1} {
		in = ResolveInteractionInput{Decision: "answer", Answers: []QuestionAnswerInput{{QuestionID: "q", Answers: []string{strings.Repeat("x", 65536-overhead+delta)}}}}
		a, err = answerForCard(card, in)
		if (err != nil) != (delta > 0) {
			t.Fatal("native response size boundary", delta, err)
		}
		if err == nil && a.ProtectedInput != nil {
			t.Fatal("protected file reference invented")
		}
	}
	in = ResolveInteractionInput{Decision: "answer", Answers: []QuestionAnswerInput{{QuestionID: "q", Answers: []string{strings.Repeat("\n", 40000)}}}}
	if _, err = answerForCard(card, in); err == nil {
		t.Fatal("escaped response exceeded native bound")
	}
}
