// Code generated from the pinned H1 mutation policy. DO NOT EDIT.
package client

// AllowsKeyedRetry requires a keyed mutation with its original-operation lookup.
func AllowsKeyedRetry(method string) bool {
	switch method {
	case "BrokerService.AssignSpecialistTask", "BrokerService.SpawnSpecialist", "GroupService.AssignGroup", "GroupService.AssignSynthesis", "GroupService.MergeGroupResults", "InteractionService.ResolveInteraction", "ProvisioningService.InstallProvisioning", "RunService.CreateWriteContinuation", "RunService.ForkRun", "RunService.StartRun", "RunService.SubmitTurn", "SpecialistService.AssignExternalSpecialistTask", "SpecialistService.HireExternalSpecialist", "SpecialistService.OpenExternalEngagement":
		return true
	default:
		return false
	}
}
