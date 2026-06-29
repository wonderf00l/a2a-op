package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	WatchNamespaces []string `yaml:"watchNamespaces" json:"watchNamespaces"`
	MetricsAddr     string   `yaml:"metricsAddr" json:"metricsAddr"`
	HealthPort      int      `yaml:"healthAddr" json:"healthAddr"`
	MCPPort         int      `yaml:"mcpAddr" json:"mcpAddr"`
	// LogLevel задаёт уровень логирования: trace, debug, info, warn, error. По умолчанию info.
	LogLevel string `yaml:"logLevel" json:"logLevel"`
}

// Load читает конфигурацию из YAML или JSON файла.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("чтение файла конфигурации %w", err)
	}

	cfg := &Config{}
	if err := unmarshalConfig(path, data, cfg); err != nil {
		return nil, fmt.Errorf("десериализация конфигурации: %w", err)
	}

	if err := validate(cfg); err != nil {
		return nil, fmt.Errorf("валидация конфигурации %w", err)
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
		return errors.New("watchNamespaces не должен быть пустым")
	}

	for i, namespace := range cfg.WatchNamespaces {
		if strings.TrimSpace(namespace) == "" {
			return fmt.Errorf("watchNamespaces[%d] не должен быть пустым", i)
		}
	}

	if cfg.MCPPort < 1 || cfg.MCPPort > 65535 {
		return errors.New("mcpAddr должен быть в диапазоне 1-65535")
	}

	if cfg.HealthPort < 1 || cfg.HealthPort > 65535 {
		return errors.New("healthAddr должен быть в диапазоне 1-65535")
	}

	return nil
}
