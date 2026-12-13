package application

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/rulyotano/testing-envs/internal/domain"
)

const (
	serviceConfigPath = ".devops/testing-env.yaml"
	maxConfigBytes    = 64 << 10
	maxSeedBytes      = 256 << 10 // per service; seeds end up in a ConfigMap, which is limited to 1 MiB
)

// serviceConfig is the .devops/testing-env.yaml file of a service repository.
type serviceConfig struct {
	Version    int               `yaml:"version"`
	Port       int               `yaml:"port"`
	HealthPath string            `yaml:"healthPath"`
	Route      string            `yaml:"route"`
	DependsOn  []string          `yaml:"dependsOn"`
	Env        map[string]string `yaml:"env"`
	Postgres   *databaseConfig   `yaml:"postgres"`
	Mongo      *databaseConfig   `yaml:"mongo"`
	RabbitMQ   bool              `yaml:"rabbitmq"`
}

type databaseConfig struct {
	Seed []string `yaml:"seed"`
}

var (
	// These values end up in Kubernetes manifests, so the patterns are strict.
	routePattern  = regexp.MustCompile(`^(/|(/[A-Za-z0-9_-]+)+)$`)
	healthPattern = regexp.MustCompile(`^/[A-Za-z0-9/_.-]*$`)
	envPattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	seedPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	placeholder   = regexp.MustCompile(`\$\{([^}]*)\}`)
)

// resolved is a service read from its repository, before placeholders are replaced.
type resolved struct {
	service   *domain.EnvironmentService // Env still holds the raw values
	dependsOn []string
}

// resolve reads the config of a service at a commit and turns it into a deployable service.
func resolve(src Source, svc *domain.Service, branch string) (*resolved, error) {
	cfg, err := readConfig(src)
	if err != nil {
		return nil, fmt.Errorf("service %s at %s: %w", svc.Name, branch, err)
	}
	out := &domain.EnvironmentService{
		Name:       svc.Name,
		Branch:     branch,
		Commit:     src.Commit(),
		Image:      svc.Image,
		Port:       cfg.Port,
		HealthPath: cfg.HealthPath,
		Route:      cfg.Route,
		RabbitMQ:   cfg.RabbitMQ,
	}
	budget := int64(maxSeedBytes)
	if err = checkEnv(cfg.Env); err == nil {
		out.Env = cfg.Env
		out.Postgres, err = readDatabase(src, cfg.Postgres, &budget, ".sql", ".sh")
	}
	if err == nil {
		out.Mongo, err = readDatabase(src, cfg.Mongo, &budget, ".js", ".sh")
	}
	if err != nil {
		return nil, fmt.Errorf("service %s at %s: %w", svc.Name, branch, err)
	}
	return &resolved{service: out, dependsOn: cfg.DependsOn}, nil
}

func invalidConfig(format string, args ...any) error {
	return fmt.Errorf("%w: %s", domain.ErrInvalidServiceConfig, fmt.Sprintf(format, args...))
}

func readConfig(src Source) (*serviceConfig, error) {
	data, err := src.ReadFile(serviceConfigPath, maxConfigBytes)
	if errors.Is(err, domain.ErrFileNotFound) {
		return nil, invalidConfig("no %s file", serviceConfigPath)
	}
	if err != nil {
		return nil, err
	}
	var cfg serviceConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, invalidConfig("%v", err)
	}
	switch {
	case cfg.Version != 1:
		return nil, invalidConfig("version must be 1")
	case cfg.Port < 1 || cfg.Port > 65535:
		return nil, invalidConfig("port must be between 1 and 65535")
	case cfg.HealthPath != "" && !healthPattern.MatchString(cfg.HealthPath):
		return nil, invalidConfig("healthPath %q is not allowed", cfg.HealthPath)
	case cfg.Route != "" && !routePattern.MatchString(cfg.Route):
		return nil, invalidConfig("route %q is not allowed", cfg.Route)
	}
	return &cfg, nil
}

func checkEnv(env map[string]string) error {
	for key := range env {
		switch {
		case !envPattern.MatchString(key):
			return invalidConfig("env name %q is not allowed", key)
		case key == "POSTGRES_URL" || key == "MONGO_URL" || key == "RABBITMQ_URL":
			return invalidConfig("env %s is set by the platform", key)
		}
	}
	return nil
}

// errUnknownPlaceholder is what a lookup returns for a name it does not know.
var errUnknownPlaceholder = errors.New("unknown placeholder")

// expand replaces the placeholders in env. lookup returns the value of a placeholder name, such
// as ENV_NAME or SERVICE_URL:users, or an error saying why there is none.
func expand(env map[string]string, lookup func(name string) (string, error)) (map[string]string, error) {
	out := make(map[string]string, len(env))
	for key, value := range env {
		v, err := expandText(value, lookup, false)
		if err != nil {
			return nil, fmt.Errorf("env %s: %w", key, err)
		}
		out[key] = v
	}
	return out, nil
}

// expandSeeds replaces the placeholders in seed scripts. Unknown ones are left as they are, since
// a .sh seed may use ${...} for its own variables.
func expandSeeds(db *domain.Database, lookup func(name string) (string, error)) error {
	if db == nil {
		return nil
	}
	for file, text := range db.Seed {
		v, err := expandText(text, lookup, true)
		if err != nil {
			return fmt.Errorf("seed %s: %w", file, err)
		}
		db.Seed[file] = v
	}
	return nil
}

func expandText(text string, lookup func(name string) (string, error), keepUnknown bool) (string, error) {
	var failed error
	out := placeholder.ReplaceAllStringFunc(text, func(match string) string {
		v, err := lookup(match[2 : len(match)-1])
		switch {
		case err == nil:
			return v
		case keepUnknown && errors.Is(err, errUnknownPlaceholder):
			return match
		case errors.Is(err, errUnknownPlaceholder):
			err = invalidConfig("%v", err)
		}
		if failed == nil {
			failed = err
		}
		return match
	})
	return out, failed
}

// readDatabase reads seed files, taking their size from budget.
func readDatabase(src Source, cfg *databaseConfig, budget *int64, extensions ...string) (*domain.Database, error) {
	if cfg == nil {
		return nil, nil
	}
	db := &domain.Database{Seed: map[string]string{}}
	for _, file := range cfg.Seed {
		name := path.Base(file)
		allowed := false
		for _, ext := range extensions {
			allowed = allowed || strings.HasSuffix(name, ext)
		}
		if !allowed || !seedPattern.MatchString(name) {
			return nil, invalidConfig("seed %q must be a %s file", file, strings.Join(extensions, " or "))
		}
		if _, dup := db.Seed[name]; dup {
			return nil, invalidConfig("two seeds are named %s", name)
		}
		data, err := src.ReadFile(file, *budget)
		if err != nil {
			if errors.Is(err, domain.ErrFileNotFound) {
				return nil, invalidConfig("seed %s does not exist", file)
			}
			return nil, err
		}
		if !utf8.Valid(data) {
			return nil, invalidConfig("seed %s is not UTF-8 text", file)
		}
		*budget -= int64(len(data))
		db.Seed[name] = string(data)
	}
	return db, nil
}
