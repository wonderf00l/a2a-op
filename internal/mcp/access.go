package mcp

import (
	"context"
	"fmt"
	"strings"

	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule"
)

// AccessChecker проверяет доступ клиента к AgentEntry по правилам AccessRuleSlice.
type AccessChecker struct {
	rulesReader accessrule.Reader
}

// NewAccessChecker создаёт новый AccessChecker.
func NewAccessChecker(rules accessrule.Reader) *AccessChecker {
	return &AccessChecker{rulesReader: rules}
}

// matchesClientCN проверяет, что все идентификаторы из записи accessList
// (разделённых запятой) содержатся в строке clientCN.
// Запись вида "CI11111111,CI00000110" требует наличия обоих CI в clientCN.
func matchesClientCN(entry, clientCN string) bool {
	for _, part := range strings.Split(entry, ",") {
		if !strings.Contains(clientCN, strings.TrimSpace(part)) {
			return false
		}
	}
	return true
}

// CheckAccess возвращает true если clientCN соответствует хотя бы одной записи
// AccessList правила с совпадающим agentId.
func (a *AccessChecker) CheckAccess(ctx context.Context, agentId, clientCN string) (bool, error) {
	rules, err := a.rulesReader.List(ctx)
	if err != nil {
		return false, fmt.Errorf("accesschecker: list rules: %w", err)
	}

	for _, slice := range rules {
		for _, rule := range slice.Spec.Rules {
			if rule.AgentEntry.AgentId != agentId {
				continue
			}

			for _, entry := range rule.AccessList {
				if matchesClientCN(entry, clientCN) {
					return true, nil
				}
			}
		}
	}

	return false, nil
}
