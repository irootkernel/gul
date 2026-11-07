package provider

import (
	"bytes"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

// InteractionAnswerSize measures the fixed H3 typed-answer JSON expansion before
// dispatch. It is never a carrier, persistent material or response digest.
func InteractionAnswerSize(kind string, a *pb.InteractionAnswer) (int, error) {
	if a == nil || a.ProtectedInput != nil {
		return 0, ErrInvalid
	}
	var b bytes.Buffer
	defer func() { clear(b.Bytes()) }()
	decision := ""
	switch a.Decision {
	case pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE:
		decision = "accept_once"
	case pb.InteractionDecision_INTERACTION_DECISION_DECLINE:
		decision = "decline"
	case pb.InteractionDecision_INTERACTION_DECISION_CANCEL:
		decision = "cancel"
	default:
		return 0, ErrInvalid
	}
	stringsArray := func(values []string) {
		b.WriteByte('[')
		for i, v := range values {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJCSString(&b, v)
		}
		b.WriteByte(']')
	}
	b.WriteByte('{')
	if kind != "input" {
		b.WriteString("\"decision\":")
		writeJCSString(&b, decision)
	}
	switch kind {
	case "command", "file":
		if len(a.Answers) != 0 || len(a.GrantedPermissions) != 0 {
			return 0, ErrInvalid
		}
	case "permission":
		if len(a.Answers) != 0 {
			return 0, ErrInvalid
		}
		b.WriteString(",\"granted_permissions\":")
		stringsArray(a.GrantedPermissions)
	case "input", "mcp":
		if len(a.GrantedPermissions) != 0 {
			return 0, ErrInvalid
		}
		if kind == "mcp" {
			b.WriteByte(',')
		}
		b.WriteString("\"answers\":{")
		for i, q := range a.Answers {
			if q == nil {
				return 0, ErrInvalid
			}
			if i > 0 {
				b.WriteByte(',')
			}
			writeJCSString(&b, q.QuestionId)
			b.WriteByte(':')
			values := append([]string(nil), q.SelectedLabels...)
			if q.Text != nil {
				values = append(values, *q.Text)
			}
			if kind == "input" {
				b.WriteString("{\"answers\":")
				stringsArray(values)
				b.WriteByte('}')
			} else {
				if len(values) != 1 {
					return 0, ErrInvalid
				}
				writeJCSString(&b, values[0])
			}
			clear(values)
		}
		b.WriteByte('}')
	default:
		return 0, ErrInvalid
	}
	b.WriteByte('}')
	return b.Len(), nil
}
