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
	MetricsPort     int      `yaml:"metricsPort" json:"metricsPort"`
	HealthPort      int      `yaml:"healthPort" json:"healthPort"`
	MCPPort         int      `yaml:"mcpPort" json:"mcpPort"`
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

	if cfg.MetricsPort != 0 && (cfg.MetricsPort < 1 || cfg.MetricsPort > 65535) {
		return errors.New("metricsPort должен быть 0 или в диапазоне 1-65535")
	}

	if cfg.MCPPort < 1 || cfg.MCPPort > 65535 {
		return errors.New("mcpPort должен быть в диапазоне 1-65535")
	}

	if cfg.HealthPort < 1 || cfg.HealthPort > 65535 {
		return errors.New("healthPort должен быть в диапазоне 1-65535")
	}

	return nil
}
