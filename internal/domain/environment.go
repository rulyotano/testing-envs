// Package domain holds the core types and rules. It depends only on the standard library.
package domain

import (
	"context"
	"fmt"
	"regexp"
	"time"
)

// Environment is the desired state of one testing environment. Its YAML form is both the file
// in the GitOps repository and the Helm values, so renaming a tag breaks the chart.
type Environment struct {
	Name      string               `yaml:"name"`
	Owner     string               `yaml:"owner"`
	Host      string               `yaml:"host"`
	CreatedAt time.Time            `yaml:"createdAt"`
	ExpiresAt time.Time            `yaml:"expiresAt"`
	Services  []EnvironmentService `yaml:"services"`
}

// EnvironmentService is one service of an environment, pinned to a commit.
type EnvironmentService struct {
	Name       string            `yaml:"name"`
	Branch     string            `yaml:"branch"`
	Commit     string            `yaml:"commit"`
	Image      string            `yaml:"image"`
	Port       int               `yaml:"port"`
	HealthPath string            `yaml:"healthPath,omitempty"`
	Route      string            `yaml:"route,omitempty"`
	Host       string            `yaml:"host,omitempty"` // its own host; empty in files written before hosts existed
	Env        map[string]string `yaml:"env,omitempty"`
	Postgres   *Database         `yaml:"postgres,omitempty"`
	Mongo      *Database         `yaml:"mongo,omitempty"`
	RabbitMQ   bool              `yaml:"rabbitmq,omitempty"`
}

// Database is a database private to one service. Seed maps file names to scripts.
type Database struct {
	Seed map[string]string `yaml:"seed"`
}

// EnvironmentRepository stores the desired state. The actor is recorded as the author of a change.
type EnvironmentRepository interface {
	Get(ctx context.Context, name string) (*Environment, error)
	List(ctx context.Context) ([]*Environment, error)
	Create(ctx context.Context, env *Environment, actor string) error
	// Update replaces an existing environment, or returns ErrEnvironmentNotFound.
	Update(ctx context.Context, env *Environment, actor string) error
	Delete(ctx context.Context, name, actor string) error
}

var environmentName = regexp.MustCompile(`^[a-z][a-z0-9]{2,29}$`)

// ValidateEnvironmentName checks a name before it is used in a file path, host or namespace.
func ValidateEnvironmentName(name string) error {
	if !environmentName.MatchString(name) {
		return fmt.Errorf("%w: environment name must be 3 to 30 lowercase letters and digits, starting with a letter", ErrInvalidInput)
	}
	return nil
}
