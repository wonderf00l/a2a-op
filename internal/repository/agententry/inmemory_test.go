package agententry

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha2 "portal.works.prod.sbt/syndevt/runtime-agent-registry/api/v1alpha2"
)

// makeEntry создаёт минимальный AgentEntry для тестов.
// k8sName используется для различения объектов при коллизии.
func makeEntry(k8sName, agentID, protocol, version string) v1alpha2.AgentEntry {
	return v1alpha2.AgentEntry{
		ObjectMeta: metav1.ObjectMeta{Name: k8sName},
		Spec: v1alpha2.AgentEntrySpec{
			AgentId:      agentID,
			Protocol:     protocol,
			AgentVersion: version,
		},
	}
}

// mk — краткий конструктор EntryKey для читаемости тестов.
func mk(agentID, protocol, version string) EntryKey {
	return EntryKey{AgentId: agentID, Protocol: protocol, Version: version}
}

func TestMemoryCacheGet(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name      string
		setup     func(c *MemoryCache)
		key       EntryKey
		wantFound bool
		wantName  string // ObjectMeta.Name — различаем объекты при коллизии
	}{
		{
			name: "найден по ключу",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			key:       mk("agent-1", "A2A", "1.0"),
			wantFound: true,
			wantName:  "foo",
		},
		{
			name:      "не найден — пустой кеш",
			setup:     func(c *MemoryCache) {},
			key:       mk("agent-1", "A2A", "1.0"),
			wantFound: false,
		},
		{
			name: "не найден — другой ключ",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			key:       mk("agent-2", "A2A", "1.0"),
			wantFound: false,
		},
		{
			name: "коллизия — Get возвращает один из объектов",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/first", makeEntry("first", "agent-1", "A2A", "1.0"))
				_ = c.Upsert(ctx, "default/second", makeEntry("second", "agent-1", "A2A", "1.0"))
			},
			key:       mk("agent-1", "A2A", "1.0"),
			wantFound: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewMemoryCache()
			tt.setup(c)

			got, found, err := c.Get(ctx, tt.key)
			require.NoError(t, err)
			require.Equal(t, tt.wantFound, found)
			if tt.wantFound && tt.wantName != "" {
				require.Equal(t, tt.wantName, got.Name)
			}
		})
	}
}

func TestMemoryCacheDelete(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name      string
		setup     func(c *MemoryCache)
		deleteKey string
		checkKey  EntryKey
		wantFound bool
		wantName  string // проверяем при коллизии, что остался правильный объект
	}{
		{
			name: "удаление существующего — Get возвращает not found",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			deleteKey: "default/foo",
			checkKey:  mk("agent-1", "A2A", "1.0"),
			wantFound: false,
		},
		{
			name:      "удаление несуществующего — нет ошибки",
			setup:     func(c *MemoryCache) {},
			deleteKey: "default/ghost",
			checkKey:  mk("agent-1", "A2A", "1.0"),
			wantFound: false,
		},
		{
			name: "удаление первого из двух при коллизии — второй остаётся доступным",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/first", makeEntry("first", "agent-1", "A2A", "1.0"))
				_ = c.Upsert(ctx, "default/second", makeEntry("second", "agent-1", "A2A", "1.0"))
			},
			deleteKey: "default/first",
			checkKey:  mk("agent-1", "A2A", "1.0"),
			wantFound: true,
			wantName:  "second",
		},
		{
			name: "удаление всех объектов при коллизии — Get возвращает not found",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/first", makeEntry("first", "agent-1", "A2A", "1.0"))
				_ = c.Upsert(ctx, "default/second", makeEntry("second", "agent-1", "A2A", "1.0"))
				_ = c.Delete(ctx, "default/first")
			},
			deleteKey: "default/second",
			checkKey:  mk("agent-1", "A2A", "1.0"),
			wantFound: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewMemoryCache()
			tt.setup(c)

			err := c.Delete(ctx, tt.deleteKey)
			require.NoError(t, err)

			got, found, err := c.Get(ctx, tt.checkKey)
			require.NoError(t, err)
			require.Equal(t, tt.wantFound, found)
			if tt.wantFound {
				require.Equal(t, tt.wantName, got.Name)
			}
		})
	}
}

func TestMemoryCacheList(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name    string
		setup   func(c *MemoryCache)
		wantLen int
	}{
		{
			name:    "пустой кеш — пустой срез",
			setup:   func(c *MemoryCache) {},
			wantLen: 0,
		},
		{
			name: "один объект",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			wantLen: 1,
		},
		{
			name: "несколько объектов",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
				_ = c.Upsert(ctx, "default/bar", makeEntry("bar", "agent-2", "A2A", "1.0"))
				_ = c.Upsert(ctx, "default/baz", makeEntry("baz", "agent-3", "A2A", "1.0"))
			},
			wantLen: 3,
		},
		{
			name: "коллизия — List возвращает все объекты",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
				_ = c.Upsert(ctx, "default/bar", makeEntry("bar", "agent-1", "A2A", "1.0"))
			},
			wantLen: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewMemoryCache()
			tt.setup(c)

			result, err := c.List(ctx)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Len(t, result, tt.wantLen)
		})
	}
}

// TestMemoryCacheUpsertIdempotent проверяет что повторный Upsert с тем же ключом
// не дублирует запись в keyToNsNames.
func TestMemoryCacheUpsertIdempotent(t *testing.T) {
	ctx := context.Background()
	c := NewMemoryCache()

	entry := makeEntry("foo", "agent-1", "A2A", "1.0")
	require.NoError(t, c.Upsert(ctx, "default/foo", entry))
	require.NoError(t, c.Upsert(ctx, "default/foo", entry))

	result, err := c.List(ctx)
	require.NoError(t, err)
	require.Len(t, result, 1)

	_, found, err := c.Get(ctx, mk("agent-1", "A2A", "1.0"))
	require.NoError(t, err)
	require.True(t, found)
}

// TestMemoryCacheUpsertKeyChangeWithCollision проверяет критичный сценарий:
// два объекта делят один EntryKey, затем один из них меняет ключ.
// Второй объект должен остаться доступным по старому ключу.
func TestMemoryCacheUpsertKeyChangeWithCollision(t *testing.T) {
	ctx := context.Background()
	c := NewMemoryCache()

	// коллизия: foo и bar делят key_A
	require.NoError(t, c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0")))
	require.NoError(t, c.Upsert(ctx, "default/bar", makeEntry("bar", "agent-1", "A2A", "1.0")))

	// foo меняет ключ на key_B
	require.NoError(t, c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "2.0")))

	// bar по-прежнему доступен через старый ключ
	_, found, err := c.Get(ctx, mk("agent-1", "A2A", "1.0"))
	require.NoError(t, err)
	require.True(t, found, "bar должен остаться доступным по key_A")

	// foo доступен через новый ключ
	_, found, err = c.Get(ctx, mk("agent-1", "A2A", "2.0"))
	require.NoError(t, err)
	require.True(t, found)

	// в List оба объекта
	result, err := c.List(ctx)
	require.NoError(t, err)
	require.Len(t, result, 2)
}

// makeEntryWithSkills создаёт AgentEntry с заданными skills, закодированными в AgentCard JSON.
func makeEntryWithSkills(k8sName, agentID, protocol, version string, skills ...string) v1alpha2.AgentEntry {
	e := makeEntry(k8sName, agentID, protocol, version)
	type skillItem struct {
		ID string `json:"id"`
	}
	type card struct {
		Skills []skillItem `json:"skills"`
	}
	items := make([]skillItem, 0, len(skills))
	for _, s := range skills {
		items = append(items, skillItem{ID: s})
	}
	b, _ := json.Marshal(card{Skills: items})
	e.Spec.AgentCard = string(b)
	return e
}

func TestMemoryCacheGetBySkill(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name      string
		setup     func(c *MemoryCache)
		skill     string
		wantNames []string // ObjectMeta.Name множество (порядок не важен)
		wantEmpty bool
	}{
		{
			name: "единственное совпадение",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntryWithSkills("foo", "agent-1", "A2A", "1.0", "skill-a"))
			},
			skill:     "skill-a",
			wantNames: []string{"foo"},
		},
		{
			name: "несколько агентов с одним skill",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntryWithSkills("foo", "agent-1", "A2A", "1.0", "skill-a"))
				_ = c.Upsert(ctx, "default/bar", makeEntryWithSkills("bar", "agent-2", "A2A", "1.0", "skill-a"))
			},
			skill:     "skill-a",
			wantNames: []string{"foo", "bar"},
		},
		{
			name:      "skill не найден — пустой кеш",
			setup:     func(c *MemoryCache) {},
			skill:     "skill-z",
			wantEmpty: true,
		},
		{
			name: "skill не найден — агенты без этого skill",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntryWithSkills("foo", "agent-1", "A2A", "1.0", "skill-b"))
			},
			skill:     "skill-a",
			wantEmpty: true,
		},
		{
			name: "после удаления агента skill недоступен",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntryWithSkills("foo", "agent-1", "A2A", "1.0", "skill-a"))
				_ = c.Delete(ctx, "default/foo")
			},
			skill:     "skill-a",
			wantEmpty: true,
		},
		{
			name: "после повторной регистрации с другими skills — старый skill недоступен, новый доступен",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntryWithSkills("foo", "agent-1", "A2A", "1.0", "skill-old"))
				_ = c.Upsert(ctx, "default/foo", makeEntryWithSkills("foo", "agent-1", "A2A", "1.0", "skill-new"))
			},
			skill:     "skill-old",
			wantEmpty: true,
		},
		{
			name: "после повторной регистрации новый skill найден",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntryWithSkills("foo", "agent-1", "A2A", "1.0", "skill-old"))
				_ = c.Upsert(ctx, "default/foo", makeEntryWithSkills("foo", "agent-1", "A2A", "1.0", "skill-new"))
			},
			skill:     "skill-new",
			wantNames: []string{"foo"},
		},
		{
			name: "агент без skills — GetBySkill не возвращает его",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			skill:     "skill-a",
			wantEmpty: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewMemoryCache()
			tt.setup(c)

			result, err := c.GetBySkill(ctx, tt.skill)
			require.NoError(t, err)
			require.NotNil(t, result)

			if tt.wantEmpty {
				require.Empty(t, result)
				return
			}

			names := make([]string, 0, len(result))
			for _, e := range result {
				names = append(names, e.Name)
			}

			require.ElementsMatch(t, tt.wantNames, names)
		})
	}
}

// TestMemoryCacheGetByNsName проверяет поиск по ключу контроллера namespace/name.
func TestMemoryCacheGetByNsName(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name      string
		setup     func(c *MemoryCache)
		nsName    string
		wantFound bool
		wantName  string
	}{
		{
			name: "найден по nsName",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			nsName:    "default/foo",
			wantFound: true,
			wantName:  "foo",
		},
		{
			name:      "не найден — пустой кеш",
			setup:     func(c *MemoryCache) {},
			nsName:    "default/foo",
			wantFound: false,
		},
		{
			name: "не найден — другой nsName",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			nsName:    "default/bar",
			wantFound: false,
		},
		{
			name: "не найден после удаления",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
				_ = c.Delete(ctx, "default/foo")
			},
			nsName:    "default/foo",
			wantFound: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewMemoryCache()
			tt.setup(c)

			got, found, err := c.GetByNsName(ctx, tt.nsName)
			require.NoError(t, err)
			require.Equal(t, tt.wantFound, found)
			if tt.wantFound {
				require.Equal(t, tt.wantName, got.Name)
			}
		})
	}
}

func TestMemoryCacheUpsertKeyChange(t *testing.T) {
	ctx := context.Background()
	c := NewMemoryCache()

	require.NoError(t, c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0")))
	require.NoError(t, c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "2.0")))

	_, found, err := c.Get(ctx, mk("agent-1", "A2A", "1.0"))
	require.NoError(t, err)
	require.False(t, found, "старый ключ должен быть недоступен")

	got, found, err := c.Get(ctx, mk("agent-1", "A2A", "2.0"))
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "foo", got.Name)

	result, err := c.List(ctx)
	require.NoError(t, err)
	require.Len(t, result, 1, "в List должен быть ровно один объект")
}
