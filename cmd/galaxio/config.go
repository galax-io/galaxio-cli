package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/galax-io/galaxio-cli/internal/templatecatalog"
	"gopkg.in/yaml.v3"
)

const configEnv = "GALAXIO_CONFIG"

type config struct {
	Template templateConfig `yaml:"template"`
}

type templateConfig struct {
	Registry string `yaml:"registry"`
}

func configPath() (string, error) {
	if path := os.Getenv(configEnv); path != "" {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".galaxio", "config.yaml"), nil
}

func loadConfig() (config, error) {
	path, err := configPath()
	if err != nil {
		return config{}, err
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return config{}, nil
		}
		return config{}, err
	}

	var cfg config
	if err := yaml.Unmarshal(payload, &cfg); err != nil {
		mayQuoteAPassword := bytes.ContainsRune(payload, '@')
		if mayQuoteAPassword {
			return config{}, fmt.Errorf("decode %s: not a valid configuration file; "+
				"its text is not shown, as it may hold a password", path)
		}
		return config{}, fmt.Errorf("decode %s: %w", path, err)
	}
	return cfg, nil
}

func saveConfig(cfg config) error {
	path, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	payload, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return writePrivate(path, payload)
}

// writePrivate writes payload to path for its owner only, as a registry address
// may hold a password. A regular file open to others is closed to them before it
// is written, and the write fails when it cannot be. What is no regular file
// keeps its mode and length.
func writePrivate(path string, payload []byte) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()

	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Mode().IsRegular() {
		if info.Mode().Perm()&0o077 != 0 {
			if err := file.Chmod(0o600); err != nil {
				return err
			}
		}
		if err := file.Truncate(0); err != nil {
			return err
		}
	}
	_, err = file.Write(payload)

	return err
}

func resolveTemplateRegistry(flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	cfg, err := loadConfig()
	if err != nil {
		return "", fmt.Errorf("load config: %w", err)
	}
	if cfg.Template.Registry != "" {
		return cfg.Template.Registry, nil
	}
	return templatecatalog.DefaultRegistrySource, nil
}
