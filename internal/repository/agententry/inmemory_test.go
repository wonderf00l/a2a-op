package agententry

import (
	"context"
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

func TestMemoryCacheGet(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name      string
		setup     func(c *MemoryCache)
		uri       string
		wantFound bool
		wantName  string // ObjectMeta.Name — различаем объекты при коллизии
	}{
		{
			name: "найден по uri",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			uri:       "agent-1/A2A/1.0",
			wantFound: true,
			wantName:  "foo",
		},
		{
			name:      "не найден — пустой кеш",
			setup:     func(c *MemoryCache) {},
			uri:       "agent-1/A2A/1.0",
			wantFound: false,
		},
		{
			name: "не найден — другой uri",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			uri:       "agent-2/A2A/1.0",
			wantFound: false,
		},
		{
			name: "коллизия — Get возвращает первый добавленный",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/first", makeEntry("first", "agent-1", "A2A", "1.0"))
				_ = c.Upsert(ctx, "default/second", makeEntry("second", "agent-1", "A2A", "1.0"))
			},
			uri:       "agent-1/A2A/1.0",
			wantFound: true,
			wantName:  "first",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewMemoryCache()
			tt.setup(c)

			got, found, err := c.Get(ctx, tt.uri)
			require.NoError(t, err)
			require.Equal(t, tt.wantFound, found)
			if tt.wantFound {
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
		checkURI  string
		wantFound bool
		wantName  string // проверяем при коллизии, что остался правильный объект
	}{
		{
			name: "удаление существующего — Get возвращает not found",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0"))
			},
			deleteKey: "default/foo",
			checkURI:  "agent-1/A2A/1.0",
			wantFound: false,
		},
		{
			name:      "удаление несуществующего — нет ошибки",
			setup:     func(c *MemoryCache) {},
			deleteKey: "default/ghost",
			checkURI:  "agent-1/A2A/1.0",
			wantFound: false,
		},
		{
			name: "удаление первого из двух при коллизии — второй остаётся доступным",
			setup: func(c *MemoryCache) {
				_ = c.Upsert(ctx, "default/first", makeEntry("first", "agent-1", "A2A", "1.0"))
				_ = c.Upsert(ctx, "default/second", makeEntry("second", "agent-1", "A2A", "1.0"))
			},
			deleteKey: "default/first",
			checkURI:  "agent-1/A2A/1.0",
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
			checkURI:  "agent-1/A2A/1.0",
			wantFound: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewMemoryCache()
			tt.setup(c)

			err := c.Delete(ctx, tt.deleteKey)
			require.NoError(t, err)

			got, found, err := c.Get(ctx, tt.checkURI)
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
// не дублирует запись в uriToNsNames.
func TestMemoryCacheUpsertIdempotent(t *testing.T) {
	ctx := context.Background()
	c := NewMemoryCache()

	entry := makeEntry("foo", "agent-1", "A2A", "1.0")
	require.NoError(t, c.Upsert(ctx, "default/foo", entry))
	require.NoError(t, c.Upsert(ctx, "default/foo", entry))

	result, err := c.List(ctx)
	require.NoError(t, err)
	require.Len(t, result, 1)

	_, found, err := c.Get(ctx, "agent-1/A2A/1.0")
	require.NoError(t, err)
	require.True(t, found)
}

// TestMemoryCacheUpsertKeyChangeWithCollision проверяет критичный сценарий:
// два объекта делят один uri, затем один из них меняет uri.
// Второй объект должен остаться доступным по старому uri.
func TestMemoryCacheUpsertKeyChangeWithCollision(t *testing.T) {
	ctx := context.Background()
	c := NewMemoryCache()

	// коллизия: foo и bar делят uri_A
	require.NoError(t, c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0")))
	require.NoError(t, c.Upsert(ctx, "default/bar", makeEntry("bar", "agent-1", "A2A", "1.0")))

	// foo меняет uri на uri_B
	require.NoError(t, c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "2.0")))

	// bar по-прежнему доступен через старый uri
	got, found, err := c.Get(ctx, "agent-1/A2A/1.0")
	require.NoError(t, err)
	require.True(t, found, "bar должен остаться доступным по uri_A")
	require.Equal(t, "bar", got.Name)

	// foo доступен через новый uri
	got, found, err = c.Get(ctx, "agent-1/A2A/2.0")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "foo", got.Name)

	// в List оба объекта
	result, err := c.List(ctx)
	require.NoError(t, err)
	require.Len(t, result, 2)
}

// TestMemoryCacheUpsertKeyChange проверяет что при изменении uri объекта
// старый uri удаляется из индекса, новый добавляется.
func TestMemoryCacheUpsertKeyChange(t *testing.T) {
	ctx := context.Background()
	c := NewMemoryCache()

	require.NoError(t, c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "1.0")))
	require.NoError(t, c.Upsert(ctx, "default/foo", makeEntry("foo", "agent-1", "A2A", "2.0")))

	_, found, err := c.Get(ctx, "agent-1/A2A/1.0")
	require.NoError(t, err)
	require.False(t, found, "старый uri должен быть недоступен")

	got, found, err := c.Get(ctx, "agent-1/A2A/2.0")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "foo", got.Name)

	result, err := c.List(ctx)
	require.NoError(t, err)
	require.Len(t, result, 1, "в List должен быть ровно один объект")
}
