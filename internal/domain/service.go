package domain

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// Service is an entry of the catalog: something that can be put in an environment.
type Service struct {
	Name  string `yaml:"name"`
	Repo  string `yaml:"repo"`
	Image string `yaml:"image"`
}

// ServiceRepository stores the catalog.
type ServiceRepository interface {
	Get(ctx context.Context, name string) (*Service, error)
}

var serviceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,28}[a-z0-9]$`)

// ValidateServiceName checks a name before it is used in a file path or as a Kubernetes name.
func ValidateServiceName(name string) error {
	// The chart uses these names for databases and the message broker.
	reserved := name == "rabbitmq" || strings.HasSuffix(name, "-postgres") || strings.HasSuffix(name, "-mongo")
	if !serviceName.MatchString(name) || reserved {
		return fmt.Errorf("%w: service name %q is not allowed", ErrInvalidInput, name)
	}
	return nil
}
