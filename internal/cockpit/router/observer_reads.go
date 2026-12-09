package router

import (
	"slices"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

// ObserverReadInvoke identifies the admitted, read-shaped Haepari and Mulgae
// Invokes that the browser boundary charges to the read bucket and bounds
// with an observer-read reservation instead of a stream slot. Every other
// shape keeps the mutation bucket and a stream slot. The router still
// validates and authorizes each request; this only selects its budget.
func ObserverReadInvoke(input Input) bool {
	switch input.Tool {
	case domain.ToolHaepari:
		return slices.Contains(contracts.HaepariObserverReads, input.Operation) &&
			input.Stream == nil && input.Workspace == "" && input.WorktreeRef == "" && input.CLI == nil &&
			input.Plan == nil && !input.Confirmed && input.Confirmation == "" && !input.Recover && input.Key == "" &&
			len(input.Arguments.Body) == 0 && len(input.Arguments.Headers) == 0
	case domain.ToolMulgae:
		return slices.Contains(contracts.MulgaeReadIDs(), input.Operation) &&
			input.Workspace != "" && input.WorktreeRef == "" && validCLIReadInput(input)
	default:
		return false
	}
}
