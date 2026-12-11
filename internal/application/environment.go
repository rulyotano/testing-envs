package application

import (
	"context"
	"fmt"
	"time"

	"github.com/rulyotano/testing-envs/internal/domain"
)

const maxServices = 20

// EnvironmentOptions configures an EnvironmentService.
type EnvironmentOptions struct {
	BaseDomain string
	BasePort   string // empty for the default HTTP port
	MaxPerUser int
	TTL        time.Duration
	Now        func() time.Time
}

// EnvironmentService manages testing environments.
type EnvironmentService struct {
	envs    domain.EnvironmentRepository
	catalog domain.ServiceRepository
	source  SourceControl
	opts    EnvironmentOptions
}

// NewEnvironmentService returns an EnvironmentService.
func NewEnvironmentService(envs domain.EnvironmentRepository, catalog domain.ServiceRepository, source SourceControl, opts EnvironmentOptions) *EnvironmentService {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &EnvironmentService{envs: envs, catalog: catalog, source: source, opts: opts}
}

// CreateEnvironmentRequest describes a new environment.
type CreateEnvironmentRequest struct {
	Name     string
	Services []ServiceSelection
}

// ServiceSelection is a service and the branch to deploy.
type ServiceSelection struct {
	Name   string
	Branch string
}

// List returns every environment, or only those of owner if it is not empty.
func (s *EnvironmentService) List(ctx context.Context, owner string) ([]*domain.Environment, error) {
	all, err := s.envs.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing environments: %w", err)
	}
	out := make([]*domain.Environment, 0, len(all))
	for _, env := range all {
		if owner == "" || env.Owner == owner {
			out = append(out, env)
		}
	}
	return out, nil
}

// Get returns one environment.
func (s *EnvironmentService) Get(ctx context.Context, name string) (*domain.Environment, error) {
	if err := domain.ValidateEnvironmentName(name); err != nil {
		return nil, err
	}
	return s.envs.Get(ctx, name)
}

// URL returns the address of an environment.
func (s *EnvironmentService) URL(env *domain.Environment) string {
	url := "http://" + env.Host
	if s.opts.BasePort != "" {
		url += ":" + s.opts.BasePort
	}
	return url
}

// Create adds an environment owned by user.
func (s *EnvironmentService) Create(ctx context.Context, user *domain.User, req CreateEnvironmentRequest) (*domain.Environment, error) {
	if err := domain.ValidateEnvironmentName(req.Name); err != nil {
		return nil, err
	}
	if err := validateSelections(req.Services); err != nil {
		return nil, err
	}
	// Fail early, before the slow part. Create below is what guarantees a unique name.
	all, err := s.envs.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing environments: %w", err)
	}
	owned := 0
	for _, env := range all {
		if env.Name == req.Name {
			return nil, fmt.Errorf("%w: %s", domain.ErrEnvironmentExists, req.Name)
		}
		if env.Owner == user.Username {
			owned++
		}
	}
	if owned >= s.opts.MaxPerUser {
		return nil, fmt.Errorf("%w: each user may have %d", domain.ErrEnvironmentLimit, s.opts.MaxPerUser)
	}

	now := s.opts.Now().UTC().Truncate(time.Second)
	env := &domain.Environment{
		Name:      req.Name,
		Owner:     user.Username,
		Host:      req.Name + "." + s.opts.BaseDomain,
		CreatedAt: now,
		ExpiresAt: now.Add(s.opts.TTL),
	}
	if env.Services, err = s.resolveServices(ctx, env, req.Services); err != nil {
		return nil, err
	}
	if err := s.envs.Create(ctx, env, user.Username); err != nil {
		return nil, fmt.Errorf("creating environment %s: %w", env.Name, err)
	}
	return env, nil
}

// Delete removes an environment, if user is allowed to.
func (s *EnvironmentService) Delete(ctx context.Context, user *domain.User, name string) error {
	env, err := s.Get(ctx, name)
	if err != nil {
		return err
	}
	if !user.CanModify(env) {
		return fmt.Errorf("%w: only its owner or an admin may delete %s", domain.ErrForbidden, name)
	}
	if err := s.envs.Delete(ctx, name, user.Username); err != nil {
		return fmt.Errorf("deleting environment %s: %w", name, err)
	}
	return nil
}

func validateSelections(selections []ServiceSelection) error {
	if len(selections) == 0 || len(selections) > maxServices {
		return fmt.Errorf("%w: select between 1 and %d services", domain.ErrInvalidInput, maxServices)
	}
	seen := map[string]bool{}
	for _, sel := range selections {
		if err := domain.ValidateServiceName(sel.Name); err != nil {
			return err
		}
		if sel.Branch == "" {
			return fmt.Errorf("%w: service %s has no branch", domain.ErrInvalidInput, sel.Name)
		}
		if seen[sel.Name] {
			return fmt.Errorf("%w: service %s is selected twice", domain.ErrInvalidInput, sel.Name)
		}
		seen[sel.Name] = true
	}
	return nil
}

// resolveServices pins every selected service to a commit and checks that they fit together.
func (s *EnvironmentService) resolveServices(ctx context.Context, env *domain.Environment, selections []ServiceSelection) ([]domain.EnvironmentService, error) {
	vars := map[string]string{"ENV_NAME": env.Name, "ENV_URL": s.URL(env)}
	selected := map[string]bool{}
	for _, sel := range selections {
		selected[sel.Name] = true
	}
	routes := map[string]string{}
	out := make([]domain.EnvironmentService, 0, len(selections))
	for _, sel := range selections {
		svc, err := s.catalog.Get(ctx, sel.Name)
		if err != nil {
			return nil, fmt.Errorf("service %s: %w", sel.Name, err)
		}
		src, err := s.source.Checkout(ctx, svc.Repo, sel.Branch)
		if err != nil {
			return nil, fmt.Errorf("service %s at %s: %w", sel.Name, sel.Branch, err)
		}
		resolved, dependsOn, err := resolve(src, svc, sel.Branch, vars)
		if err != nil {
			return nil, err
		}
		for _, dep := range dependsOn {
			if !selected[dep] {
				return nil, fmt.Errorf("%w: %s needs %s", domain.ErrMissingDependency, sel.Name, dep)
			}
		}
		if resolved.Route != "" {
			if other, taken := routes[resolved.Route]; taken {
				return nil, fmt.Errorf("%w: %s and %s both use %s", domain.ErrRouteConflict, other, sel.Name, resolved.Route)
			}
			routes[resolved.Route] = sel.Name
		}
		out = append(out, *resolved)
	}
	return out, nil
}
