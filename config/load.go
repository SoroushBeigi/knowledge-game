package config

import (
	"fmt"
	"strings"

	"github.com/joho/godotenv"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

func Load(ymlConfigPath string) (*Config, error) {
	if err := godotenv.Load(".env"); err != nil {
		return nil, fmt.Errorf("load .env: %w", err)
	}
	var k = koanf.New(".")

	if err := k.Load(confmap.Provider(defaultConf, "."), nil); err != nil {
		return nil, fmt.Errorf("load default config: %w", err)
	}

	if err := k.Load(file.Provider(ymlConfigPath), yaml.Parser()); err != nil {
		return nil, fmt.Errorf("load config file %q: %w", ymlConfigPath, err)
	}

	if err := k.Load(env.Provider("GAMEAPP_", ".", func(s string) string {
		s = strings.TrimPrefix(s, "GAMEAPP_")
		s = strings.ToLower(s)
		return strings.Replace(s, "__", ".", -1)
	}), nil); err != nil {
		return nil, fmt.Errorf("load environment config: %w", err)
	}

	var cfg Config
	if err := k.Unmarshal("", &cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}

	if len([]byte(strings.TrimSpace(cfg.Auth.SignKey))) < 32 {
		return nil, fmt.Errorf("auth signing key must be at least 32 bytes")
	}

	return &cfg, nil
}
