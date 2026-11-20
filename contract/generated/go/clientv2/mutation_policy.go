// Code generated from the public-v2 pins. DO NOT EDIT.
package client

const StartReconciliationDescriptorSHA256 = "c34b1da680ef7f8edfd8eb744047b0981311a4076b3c05c3d4adb4986565f8f5"

// AllowsKeyedRetry requires a keyed mutation with its original-operation lookup.
func AllowsKeyedRetry(method string) bool {
	switch method {
	case "BrokerService.AssignSpecialistTask", "BrokerService.SpawnSpecialist", "GroupService.AssignGroup", "GroupService.AssignSynthesis", "GroupService.MergeGroupResults", "InteractionService.ResolveInteraction", "ProvisioningService.InstallProvisioning", "RunService.CreateWriteContinuation", "RunService.ForkRun", "RunService.StartRun", "RunService.SubmitTurn", "SpecialistService.AssignExternalSpecialistTask", "SpecialistService.HireExternalSpecialist", "SpecialistService.OpenExternalEngagement":
		return true
	default:
		return false
	}
}
