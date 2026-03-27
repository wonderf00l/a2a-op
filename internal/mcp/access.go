package mcp

import (
	"context"
	"fmt"

	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule"
)

// AccessChecker проверяет доступ клиента к AgentEntry по правилам AccessRuleSlice.
type AccessChecker struct {
	rules accessrule.Reader
}

// NewAccessChecker создаёт новый AccessChecker.
func NewAccessChecker(rules accessrule.Reader) *AccessChecker {
	return &AccessChecker{rules: rules}
}

// CheckAccess возвращает true если clientCN найден в AccessList хотя бы одного
// правила с совпадающим agentId.
func (a *AccessChecker) CheckAccess(ctx context.Context, agentId, clientCN string) (bool, error) {
	slices, err := a.rules.List(ctx)
	if err != nil {
		return false, fmt.Errorf("accesschecker: список правил: %w", err)
	}
	for _, slice := range slices {
		for _, rule := range slice.Spec.Rules {
			if rule.AgentEntry.AgentId != agentId {
				continue
			}
			for _, allowed := range rule.AccessList {
				if allowed == clientCN {
					return true, nil
				}
			}
		}
	}
	return false, nil
}
