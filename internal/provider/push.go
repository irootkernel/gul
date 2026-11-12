package provider

// PushInteractionKind accepts only the checked TASK-079 decision kinds.
// Unknown/unsupported variants cannot become approval notifications.
func PushInteractionKind(kind string) bool {
	switch kind {
	case "INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL",
		"INTERACTION_KIND_FILE_CHANGE_APPROVAL",
		"INTERACTION_KIND_USER_INPUT",
		"INTERACTION_KIND_PERMISSION_REQUEST",
		"INTERACTION_KIND_MCP_ELICITATION":
		return true
	default:
		return false
	}
}
