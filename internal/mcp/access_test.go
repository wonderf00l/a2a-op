package mcp

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule/mocks"
)

func TestMatchesClientCN(t *testing.T) {
	tests := []struct {
		name     string
		entry    string
		clientCN string
		want     bool
	}{
		{"одиночный CI совпадает точно", "CI11111111", "CI11111111", true},
		{"одиночный CI не совпадает", "CI11111111", "CI22222222", false},
		{"одиночный CI совпадает в составном clientCN", "CI11111111", "CI11111111-CI00000110", true},
		{"одиночный CI не совпадает в составном clientCN", "CI99999999", "CI11111111-CI00000110", false},
		{"составной: оба CI в clientCN", "CI11111111,CI00000110", "CI11111111-CI00000110", true},
		{"составной: только первый CI в clientCN", "CI11111111,CI00000110", "CI11111111-CI99999999", false},
		{"составной: только второй CI в clientCN", "CI99999999,CI00000110", "CI11111111-CI00000110", false},
		{"составной: ни один не совпадает", "CI99999999,CI88888888", "CI11111111-CI00000110", false},
		{"пробелы вокруг запятой", "CI11111111, CI00000110", "CI11111111-CI00000110", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, matchesClientCN(tc.entry, tc.clientCN))
		})
	}
}

func TestAccessChecker_CheckAccess(t *testing.T) {
	const (
		agentID  = "agent-001"
		clientCN = "client-cn-001"
	)

	ruleMatch := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{
					AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: agentID},
					AccessList: []string{clientCN, "other-client"},
				},
			},
		},
	}

	ruleDifferentCN := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{
					AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: agentID},
					AccessList: []string{"other-client-1", "other-client-2"},
				},
			},
		},
	}

	ruleDifferentAgent := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{
					AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: "agent-999"},
					AccessList: []string{clientCN},
				},
			},
		},
	}

	tests := []struct {
		name        string
		setupMock   func(m *mocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice])
		agentId     string
		clientCN    string
		wantAllowed bool
		wantErr     bool
	}{
		{
			name: "access_allowed",
			setupMock: func(m *mocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{ruleMatch}, nil)
			},
			agentId:     agentID,
			clientCN:    clientCN,
			wantAllowed: true,
		},
		{
			name: "access_denied_cn_mismatch",
			setupMock: func(m *mocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{ruleDifferentCN}, nil)
			},
			agentId:     agentID,
			clientCN:    clientCN,
			wantAllowed: false,
		},
		{
			name: "no_rule_for_agent_id",
			setupMock: func(m *mocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{ruleDifferentAgent}, nil)
			},
			agentId:     agentID,
			clientCN:    clientCN,
			wantAllowed: false,
		},
		{
			name: "list_error",
			setupMock: func(m *mocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return(nil, errors.New("хранилище недоступно"))
			},
			agentId:  agentID,
			clientCN: clientCN,
			wantErr:  true,
		},
		{
			name: "multi_slices_rule_in_last",
			setupMock: func(m *mocks.MockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{
					ruleDifferentAgent,
					ruleDifferentCN,
					ruleMatch,
				}, nil)
			},
			agentId:     agentID,
			clientCN:    clientCN,
			wantAllowed: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockReader := mocks.NewMockRepository[string, string, v1alpha2.AgentEntryAccessRuleSlice](ctrl)
			tc.setupMock(mockReader)

			checker := NewAccessChecker(mockReader)
			got, err := checker.CheckAccess(context.Background(), tc.agentId, tc.clientCN)

			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantAllowed, got)
		})
	}
}
