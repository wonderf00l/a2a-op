package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config описывает конфигурацию процесса.
type Config struct {
	WatchNamespaces []string `yaml:"watchNamespaces" json:"watchNamespaces"`
	MetricsAddr     string   `yaml:"metricsAddr" json:"metricsAddr"`
	HealthAddr      string   `yaml:"healthAddr" json:"healthAddr"`
	MCPAddr         string   `yaml:"mcpAddr" json:"mcpAddr"`
}

// Load читает конфигурацию из YAML или JSON файла.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("чтение конфига %q: %w", path, err)
	}

	cfg := &Config{}
	if err := unmarshalConfig(path, data, cfg); err != nil {
		return nil, fmt.Errorf("декодирование конфига %q: %w", path, err)
	}

	if err := validate(cfg); err != nil {
		return nil, fmt.Errorf("валидация конфига %q: %w", path, err)
	}

	return cfg, nil
}

func unmarshalConfig(path string, data []byte, cfg *Config) error {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".json" {
		return json.Unmarshal(data, cfg)
	}

	return yaml.Unmarshal(data, cfg)
}

func validate(cfg *Config) error {
	if len(cfg.WatchNamespaces) == 0 {
		return fmt.Errorf("watchNamespaces не должен быть пустым")
	}

	for i, namespace := range cfg.WatchNamespaces {
		if strings.TrimSpace(namespace) == "" {
			return fmt.Errorf("watchNamespaces[%d] не должен быть пустым", i)
		}
	}

	if strings.TrimSpace(cfg.MCPAddr) == "" {
		return fmt.Errorf("mcpAddr не должен быть пустым")
	}

	return nil
}
