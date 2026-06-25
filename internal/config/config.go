package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
	"portal.works.prod.sbt/syndevt/runtime-agent-registry/internal/search"
)

type Config struct {
	WatchNamespaces []string     `yaml:"watchNamespaces" json:"watchNamespaces"`
	MetricsAddr     string       `yaml:"metricsAddr" json:"metricsAddr"`
	HealthAddr      string       `yaml:"healthAddr" json:"healthAddr"`
	MCPAddr         string       `yaml:"mcpAddr" json:"mcpAddr"`
	HTTPAddr        string       `yaml:"httpAddr" json:"httpAddr"`
	// LogLevel задаёт уровень логирования: trace, debug, info, warn, error. По умолчанию info.
	LogLevel string       `yaml:"logLevel" json:"logLevel"`
	Search   SearchConfig `yaml:"search" json:"search"`
}

type SearchConfig struct {
	ShortTokenWhitelist []string `yaml:"shortTokenWhitelist" json:"shortTokenWhitelist"`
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

	if strings.TrimSpace(cfg.MCPAddr) == "" {
		return errors.New("mcpAddr не должен быть пустым")
	}

	if err := validateSearchConfig(cfg); err != nil {
		return err
	}

	return nil
}

func validateSearchConfig(cfg *Config) error {
	validator := search.DefaultConfig()
	warnings := validator.AddShortTokens(cfg.Search.ShortTokenWhitelist)
	if len(warnings) > 0 {
		return fmt.Errorf("search.shortTokenWhitelist: %s", strings.Join(warnings, "; "))
	}
	return nil
}
