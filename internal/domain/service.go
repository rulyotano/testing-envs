package domain

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Service is an entry of the catalog: something that can be put in an environment.
type Service struct {
	Name  string `yaml:"name"`
	Repo  string `yaml:"repo"`
	Image string `yaml:"image"`
}

// ServiceRepository stores the catalog. The actor is recorded as the author of a change.
type ServiceRepository interface {
	Get(ctx context.Context, name string) (*Service, error)
	List(ctx context.Context) ([]*Service, error)
	// Put creates or replaces a service.
	Put(ctx context.Context, svc *Service, actor string) error
	// Delete returns ErrServiceNotFound if there is no such service.
	Delete(ctx context.Context, name, actor string) error
}

var (
	serviceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,28}[a-z0-9]$`)
	// An image name without a tag: an optional registry host with port, then a path.
	imageName = regexp.MustCompile(`^([a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?/)?[a-z0-9]+([._-][a-z0-9]+)*(/[a-z0-9]+([._-][a-z0-9]+)*)*$`)
)

// ValidateServiceName checks a name before it is used in a file path or as a Kubernetes name.
func ValidateServiceName(name string) error {
	// The chart uses these names for databases and the message broker.
	reserved := name == "rabbitmq" || strings.HasSuffix(name, "-postgres") || strings.HasSuffix(name, "-mongo")
	if !serviceName.MatchString(name) || reserved {
		return fmt.Errorf("%w: service name %q is not allowed", ErrInvalidInput, name)
	}
	return nil
}

// Validate checks a catalog entry.
func (s *Service) Validate() error {
	if err := ValidateServiceName(s.Name); err != nil {
		return err
	}
	repo, err := url.Parse(s.Repo)
	if err != nil || (repo.Scheme != "http" && repo.Scheme != "https") || repo.Host == "" || repo.User != nil {
		return fmt.Errorf("%w: repo must be an http or https URL without credentials", ErrInvalidInput)
	}
	if len(s.Image) > 200 || !imageName.MatchString(s.Image) {
		return fmt.Errorf("%w: image must be a lowercase image name without a tag, like registry.example.com/team/orders", ErrInvalidInput)
	}
	return nil
}
