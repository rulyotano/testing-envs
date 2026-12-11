// Package config loads settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"time"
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

	KubeContext     string // empty for the kubeconfig's current context
	ArgoCDNamespace string
	RegistryURL     string // optional; see registry.Options
	RegistryUser    string
	RegistryPass    string
	ExpiryInterval  time.Duration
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

		KubeContext:     getenv("KUBE_CONTEXT"),
		ArgoCDNamespace: orDefault(getenv("ARGOCD_NAMESPACE"), "argocd"),
		RegistryURL:     getenv("REGISTRY_URL"),
		RegistryUser:    getenv("REGISTRY_USERNAME"),
		RegistryPass:    getenv("REGISTRY_PASSWORD"),
		ExpiryInterval:  10 * time.Minute,
	}
	cfg.ListenAddr = orDefault(cfg.ListenAddr, "127.0.0.1:8080")
	if v := getenv("EXPIRY_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Second {
			errs = append(errs, fmt.Errorf("EXPIRY_INTERVAL %q must be a duration of at least 1s, such as 10m", v))
		}
		cfg.ExpiryInterval = d
	}
	if cfg.JWTSecret != "" && len(cfg.JWTSecret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 bytes"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("loading configuration: %w", err)
	}
	return cfg, nil
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
