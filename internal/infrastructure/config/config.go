// Package config loads settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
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
	KubeServer      string // optional; replaces the kubeconfig's server address
	ArgoCDNamespace string
	RegistryURL     string // optional; see registry.Options
	RegistryUser    string
	RegistryPass    string
	ExpiryInterval  time.Duration

	// GitURLRewrites change the start of service repository URLs before the API fetches them,
	// like git's url.<base>.insteadOf. For when the API sees the Git server under another name.
	GitURLRewrites []URLRewrite
	WebDir         string // optional; the built web app to serve next to /api
}

// URLRewrite replaces the prefix From with To.
type URLRewrite struct{ From, To string }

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
		JWTSecret:   getenv("JWT_SECRET"),
		UsersFile:   required("USERS_FILE"),

		KubeContext:     getenv("KUBE_CONTEXT"),
		KubeServer:      getenv("KUBE_SERVER"),
		ArgoCDNamespace: orDefault(getenv("ARGOCD_NAMESPACE"), "argocd"),
		RegistryURL:     getenv("REGISTRY_URL"),
		RegistryUser:    getenv("REGISTRY_USERNAME"),
		RegistryPass:    getenv("REGISTRY_PASSWORD"),
		ExpiryInterval:  10 * time.Minute,
		WebDir:          getenv("WEB_DIR"),
	}
	cfg.ListenAddr = orDefault(cfg.ListenAddr, "127.0.0.1:8080")
	if v := getenv("EXPIRY_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Second {
			errs = append(errs, fmt.Errorf("EXPIRY_INTERVAL %q must be a duration of at least 1s, such as 10m", v))
		}
		cfg.ExpiryInterval = d
	}
	cfg.JWTSecret, errs = jwtSecret(getenv, cfg.JWTSecret, errs)
	cfg.GitURLRewrites, errs = rewrites(getenv("GIT_URL_REWRITE"), errs)
	if cfg.JWTSecret != "" && len(cfg.JWTSecret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 bytes"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("loading configuration: %w", err)
	}
	return cfg, nil
}

// jwtSecret takes JWT_SECRET, or else the contents of JWT_SECRET_FILE.
func jwtSecret(getenv func(string) string, secret string, errs []error) (string, []error) {
	path := getenv("JWT_SECRET_FILE")
	switch {
	case secret != "" && path != "":
		return "", append(errs, errors.New("set JWT_SECRET or JWT_SECRET_FILE, not both"))
	case secret != "":
		return secret, errs
	case path == "":
		return "", append(errs, errors.New("JWT_SECRET is not set"))
	}
	data, err := os.ReadFile(path) // #nosec G304 -- the path comes from the operator
	if err != nil {
		return "", append(errs, fmt.Errorf("reading JWT_SECRET_FILE: %w", err))
	}
	return strings.TrimSpace(string(data)), errs
}

// rewrites parses "from=to,from=to".
func rewrites(v string, errs []error) ([]URLRewrite, []error) {
	var out []URLRewrite
	for _, pair := range strings.Split(v, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		from, to, ok := strings.Cut(pair, "=")
		if !ok || from == "" || to == "" {
			errs = append(errs, fmt.Errorf("GIT_URL_REWRITE %q must look like http://from/=http://to/", pair))
			continue
		}
		out = append(out, URLRewrite{From: from, To: to})
	}
	return out, errs
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
