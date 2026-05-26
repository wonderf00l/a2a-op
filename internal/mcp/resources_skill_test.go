package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
	"github.com/rs/zerolog"
	"go.uber.org/mock/gomock"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
	accessmocks "portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/accessrule/mocks"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/repository/agententry"
)

// makeSkillEntry создаёт AgentEntry с указанными skills, закодированными в AgentCard JSON.
// Параметр card используется если он непустой (готовый JSON); иначе agentCard строится из skills.
func makeSkillEntry(name, agentID, card string, skills ...string) v1alpha2.AgentEntry {
	agentCard := card
	if agentCard == "" {
		type skillItem struct {
			ID string `json:"id"`
		}
		type cardStruct struct {
			Skills []skillItem `json:"skills"`
		}
		items := make([]skillItem, 0, len(skills))
		for _, s := range skills {
			items = append(items, skillItem{ID: s})
		}
		b, _ := json.Marshal(cardStruct{Skills: items})
		agentCard = string(b)
	}
	return v1alpha2.AgentEntry{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: v1alpha2.AgentEntrySpec{
			Name:         name,
			AgentId:      agentID,
			AgentVersion: "1.0",
			Protocol:     "A2A",
			AgentCard:    agentCard,
		},
	}
}

// newSkillTestServer создаёт Server для тестов с MemoryCache и mock accessrule.Reader.
func newSkillTestServer(t *testing.T, cache *agententry.MemoryCache, rulesReader *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice]) *Server {
	t.Helper()
	return &Server{
		agentsReader:  cache,
		accessChecker: &AccessChecker{rulesReader: rulesReader},
		logger:        zerolog.Nop(),
	}
}

// buildSkillRequest строит ReadResourceRequest для agent-by-skill://{skill}.
func buildSkillRequest(skill, cn string) mcp.ReadResourceRequest {
	req := mcp.ReadResourceRequest{}
	req.Params.URI = "agent-by-skill://" + skill
	req.Header = http.Header{}
	if cn != "" {
		req.Header.Set("x-agent-CN", "CN="+cn)
	}
	return req
}

func TestParseSkillURI(t *testing.T) {
	tests := []struct {
		name      string
		uri       string
		wantSkill string
		wantErr   bool
	}{
		{"valid", "agent-by-skill://translate", "translate", false},
		{"valid with dashes", "agent-by-skill://my-complex-skill-v2", "my-complex-skill-v2", false},
		{"wrong scheme", "agent://foo/A2A/1.0", "", true},
		{"empty skill", "agent-by-skill://", "", true},
		{"no scheme", "translate", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			skill, err := parseSkillURI(tt.uri)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantSkill, skill)
		})
	}
}

func TestHandleReadAgentBySkill(t *testing.T) {
	const (
		skill    = "translate"
		agentID  = "agent-translator"
		clientCN = "client-ci"
		cardJSON = `{"name":"Translator","skills":[{"id":"translate"}]}`
	)

	ctx := context.Background()

	allowRule := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{
					AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: agentID},
					AccessList: []string{clientCN},
				},
			},
		},
	}

	denyRule := v1alpha2.AgentEntryAccessRuleSlice{
		Spec: v1alpha2.AgentEntryAccessRuleSliceSpec{
			Rules: []v1alpha2.AccessRule{
				{
					AgentEntry: v1alpha2.AccessRuleAgentEntry{AgentId: agentID},
					AccessList: []string{"other-client"},
				},
			},
		},
	}

	tests := []struct {
		name       string
		setupCache func(c *agententry.MemoryCache)
		setupMock  func(m *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice])
		skill      string
		cn         string
		wantCard   string
		wantErr    bool
	}{
		{
			name: "success — allowed CN gets agent card",
			setupCache: func(c *agententry.MemoryCache) {
				_ = c.Upsert(ctx, "default/translator", makeSkillEntry("translator", agentID, cardJSON, skill))
			},
			setupMock: func(m *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{allowRule}, nil)
			},
			skill:    skill,
			cn:       clientCN,
			wantCard: cardJSON,
		},
		{
			name: "access denied — no accessible agent",
			setupCache: func(c *agententry.MemoryCache) {
				_ = c.Upsert(ctx, "default/translator", makeSkillEntry("translator", agentID, cardJSON, skill))
			},
			setupMock: func(m *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{denyRule}, nil)
			},
			skill:   skill,
			cn:      clientCN,
			wantErr: true,
		},
		{
			name:       "skill not found — empty cache",
			setupCache: func(_ *agententry.MemoryCache) {},
			setupMock:  func(_ *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice]) {},
			skill:      skill,
			cn:         clientCN,
			wantErr:    true,
		},
		{
			name:       "malformed URI — missing skill",
			setupCache: func(_ *agententry.MemoryCache) {},
			setupMock:  func(_ *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice]) {},
			skill:      "",    // will produce agent-by-skill:// which is invalid
			cn:         clientCN,
			wantErr:    true,
		},
		{
			name: "missing CN header — error",
			setupCache: func(c *agententry.MemoryCache) {
				_ = c.Upsert(ctx, "default/translator", makeSkillEntry("translator", agentID, cardJSON, skill))
			},
			setupMock: func(_ *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice]) {},
			skill:     skill,
			cn:        "", // empty → no CN= prefix
			wantErr:   true,
		},
		{
			name: "GetBySkill error propagated — access check error skipped, no result",
			setupCache: func(c *agententry.MemoryCache) {
				_ = c.Upsert(ctx, "default/translator", makeSkillEntry("translator", agentID, cardJSON, skill))
			},
			setupMock: func(m *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice]) {
				m.EXPECT().List(gomock.Any()).Return(nil, errors.New("rules unavailable"))
			},
			skill:   skill,
			cn:      clientCN,
			wantErr: true,
		},
		{
			name: "первый агент запрещён, второй разрешён — возвращает разрешённый",
			setupCache: func(c *agententry.MemoryCache) {
				_ = c.Upsert(ctx, "default/agent1", makeSkillEntry("agent1", "agent-denied", cardJSON, skill))
				_ = c.Upsert(ctx, "default/agent2", makeSkillEntry("agent2", agentID, cardJSON, skill))
			},
			setupMock: func(m *accessmocks.MockReader[v1alpha2.AgentEntryAccessRuleSlice]) {
				// порядок итерации по map недетерминирован, поэтому используем AnyTimes
				m.EXPECT().List(gomock.Any()).Return([]v1alpha2.AgentEntryAccessRuleSlice{allowRule}, nil).AnyTimes()
			},
			skill:    skill,
			cn:       clientCN,
			wantCard: cardJSON,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockRules := accessmocks.NewMockReader[v1alpha2.AgentEntryAccessRuleSlice](ctrl)
			tt.setupMock(mockRules)

			cache := agententry.NewMemoryCache()
			tt.setupCache(cache)

			srv := newSkillTestServer(t, cache, mockRules)

			req := buildSkillRequest(tt.skill, tt.cn)

			got, err := srv.handleReadAgentBySkill(ctx, req)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Len(t, got, 1)
			text, ok := got[0].(mcp.TextResourceContents)
			require.True(t, ok)
			require.Equal(t, tt.wantCard, text.Text)
			require.Equal(t, "application/json", text.MIMEType)
		})
	}
}
