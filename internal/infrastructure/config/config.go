// Package config loads settings from environment variables.
package config

import (
	"errors"
	"fmt"
)

// Config holds the settings of the API.
type Config struct {
	ListenAddr  string
	BaseDomain  string
	BasePort    string
	GitOpsRepo  string
	GitUsername string
	GitToken    string
	JWTSecret   string
	UsersFile   string
}

// Load reads the settings with getenv, usually os.Getenv. It reports every missing one at once.
func Load(getenv func(string) string) (*Config, error) {
	var errs []error
	required := func(key string) string {
		v := getenv(key)
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is not set", key))
		}
		return v
	}
	cfg := &Config{
		ListenAddr:  getenv("LISTEN_ADDR"),
		BaseDomain:  required("BASE_DOMAIN"),
		BasePort:    getenv("BASE_PORT"),
		GitOpsRepo:  required("GITOPS_REPO"),
		GitUsername: getenv("GIT_USERNAME"),
		GitToken:    getenv("GIT_TOKEN"),
		JWTSecret:   required("JWT_SECRET"),
		UsersFile:   required("USERS_FILE"),
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:8080"
	}
	if cfg.JWTSecret != "" && len(cfg.JWTSecret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 bytes"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("loading configuration: %w", err)
	}
	return cfg, nil
}
