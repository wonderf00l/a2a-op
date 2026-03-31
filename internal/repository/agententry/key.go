package agententry

// EntryKey — типизированный ключ для поиска AgentEntry по бизнес-идентификатору.
type EntryKey struct {
	AgentId  string
	Protocol string
	Version  string
}
