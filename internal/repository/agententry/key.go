package agententry

// EntryKey — типизированный ключ для поиска AgentEntry по бизнес-идентификатору.
type EntryKey struct {
	AgentId  string
	Protocol string
	Version  string
}

// String возвращает строковое представление ключа для логирования.
func (k EntryKey) String() string {
	return k.AgentId + "/" + k.Protocol + "/" + k.Version
}

