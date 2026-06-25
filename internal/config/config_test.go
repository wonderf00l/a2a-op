package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		path    string
		content string
		want    *Config
		wantErr string
	}{
		{
			name:    "valid yaml file",
			path:    "config.yaml",
			content: "watchNamespaces:\n  - agent-system\nmetricsAddr: :8080\nhealthAddr: :8081\nmcpAddr: :8090\n",
			want: &Config{
				WatchNamespaces: []string{"agent-system"},
				MetricsAddr:     ":8080",
				HealthAddr:      ":8081",
				MCPAddr:         ":8090",
			},
		},
		{
			name:    "file not found",
			path:    "missing.yaml",
			wantErr: "чтение файла конфигурации",
		},
		{
			name:    "invalid yaml",
			path:    "config.yaml",
			content: "watchNamespaces:\n  - agent-system\n: broken\n",
			wantErr: "десериализация конфигурации",
		},
		{
			name:    "empty watch namespaces",
			path:    "config.yaml",
			content: "watchNamespaces: []\nmetricsAddr: :8080\nhealthAddr: :8081\nmcpAddr: :8090\n",
			wantErr: "watchNamespaces не должен быть пустым",
		},
		{
			name:    "valid yaml file with search short tokens",
			path:    "config.yaml",
			content: "watchNamespaces:\n  - agent-system\nmetricsAddr: :8080\nhealthAddr: :8081\nmcpAddr: :8090\nsearch:\n  shortTokenWhitelist:\n    - dsr\n    - ead\n",
			want: &Config{
				WatchNamespaces: []string{"agent-system"},
				MetricsAddr:     ":8080",
				HealthAddr:      ":8081",
				MCPAddr:         ":8090",
				Search: SearchConfig{
					ShortTokenWhitelist: []string{"dsr", "ead"},
				},
			},
		},
		{
			name:    "rejects noisy search short token",
			path:    "config.yaml",
			content: "watchNamespaces:\n  - agent-system\nmetricsAddr: :8080\nhealthAddr: :8081\nmcpAddr: :8090\nsearch:\n  shortTokenWhitelist:\n    - in\n",
			wantErr: "search.shortTokenWhitelist",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := filepath.Join(dir, tt.path)

			if tt.content != "" {
				err := os.WriteFile(path, []byte(tt.content), 0o600)
				if err != nil {
					t.Fatalf("write config file: %v", err)
				}
			}

			cfg, err := Load(path)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %q", tt.wantErr, err.Error())
				}
				return
			}

			if err != nil {
				t.Fatalf("Load returned error: %v", err)
			}
			if !reflect.DeepEqual(cfg, tt.want) {
				t.Fatalf("config mismatch: got %#v want %#v", cfg, tt.want)
			}
		})
	}
}
