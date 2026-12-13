package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/rulyotano/testing-envs/internal/domain"
)

const (
	maxServices = 20
	// ExpiryActor is recorded as the author when an environment expires.
	ExpiryActor = "expiry"
)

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
	cluster StatusReader
	images  *imageCache
	opts    EnvironmentOptions
}

// NewEnvironmentService returns an EnvironmentService.
func NewEnvironmentService(envs domain.EnvironmentRepository, catalog domain.ServiceRepository, source SourceControl,
	cluster StatusReader, registry ImageRegistry, opts EnvironmentOptions,
) *EnvironmentService {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &EnvironmentService{
		envs: envs, catalog: catalog, source: source, cluster: cluster, opts: opts,
		images: &imageCache{registry: registry, known: map[string]bool{}},
	}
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

// EnvironmentView is an environment with its current status. While it is being deleted, only
// Name, Owner and Host are set.
type EnvironmentView struct {
	domain.Environment
	Status   Status
	Services []ServiceView
}

// ServiceView is one service of an environment with its current status.
type ServiceView struct {
	domain.EnvironmentService
	Status  Status
	Message string
}

// List returns every environment, or only those of owner if it is not empty.
func (s *EnvironmentService) List(ctx context.Context, owner string) ([]*EnvironmentView, error) {
	all, err := s.envs.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing environments: %w", err)
	}
	observed := map[string]*Observed{}
	list, clusterErr := s.cluster.List(ctx)
	if clusterErr != nil {
		slog.Warn("reading the cluster", "error", clusterErr)
	}
	for _, obs := range list {
		observed[obs.Name] = obs
	}
	check := s.images.check()
	out := make([]*EnvironmentView, 0, len(all))
	for _, env := range all {
		if owner == "" || env.Owner == owner {
			out = append(out, s.view(ctx, env, observed[env.Name], clusterErr != nil, check))
		}
		delete(observed, env.Name)
	}
	for _, obs := range observed { // what is left has no file
		if owner == "" || obs.Owner == owner {
			out = append(out, s.deleting(obs))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Get returns one environment.
func (s *EnvironmentService) Get(ctx context.Context, name string) (*EnvironmentView, error) {
	if err := domain.ValidateEnvironmentName(name); err != nil {
		return nil, err
	}
	env, err := s.envs.Get(ctx, name)
	if errors.Is(err, domain.ErrEnvironmentNotFound) {
		if obs, clusterErr := s.cluster.Get(ctx, name); clusterErr == nil && obs != nil {
			return s.deleting(obs), nil
		}
	}
	if err != nil {
		return nil, err
	}
	return s.observe(ctx, env), nil
}

// URL returns the address of an environment.
func (s *EnvironmentService) URL(env *domain.Environment) string {
	return s.HostURL(env.Host)
}

// HostURL is the address of a host of an environment or of one of its services.
func (s *EnvironmentService) HostURL(host string) string {
	if host == "" {
		return ""
	}
	url := "http://" + host
	if s.opts.BasePort != "" {
		url += ":" + s.opts.BasePort
	}
	return url
}

// serviceHost is the host of a service: <env>-<service>.<base domain>. Environment
// names have no "-", so names never clash, and it stays one DNS level under the base domain.
func (s *EnvironmentService) serviceHost(env, service string) string {
	return env + "-" + service + "." + s.opts.BaseDomain
}

// Create adds an environment owned by user.
func (s *EnvironmentService) Create(ctx context.Context, user *domain.User, req CreateEnvironmentRequest) (*EnvironmentView, error) {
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
	// Argo CD would recreate it only after the old one is gone, mixing old and new.
	switch obs, err := s.cluster.Get(ctx, req.Name); {
	case err != nil:
		slog.Warn("cannot check whether an old environment is still being deleted", "name", req.Name, "error", err)
	case obs != nil:
		return nil, fmt.Errorf("%w: %s; try again in a minute", domain.ErrEnvironmentDeleting, req.Name)
	}
	now := s.now()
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
	return s.view(ctx, env, nil, false, s.images.check()), nil
}

// Update replaces the services of an environment with the latest commit of each branch, and
// resets its expiry. Sending the same services again redeploys and extends it.
func (s *EnvironmentService) Update(ctx context.Context, user *domain.User, name string, services []ServiceSelection) (*EnvironmentView, error) {
	if err := domain.ValidateEnvironmentName(name); err != nil {
		return nil, err
	}
	if err := validateSelections(services); err != nil {
		return nil, err
	}
	old, err := s.envs.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if !user.CanModify(old) {
		return nil, fmt.Errorf("%w: only its owner or an admin may change %s", domain.ErrForbidden, name)
	}
	env := *old
	env.ExpiresAt = s.now().Add(s.opts.TTL)
	if env.Services, err = s.resolveServices(ctx, &env, services); err != nil {
		return nil, err
	}
	if err := s.envs.Update(ctx, &env, user.Username); err != nil {
		return nil, fmt.Errorf("updating environment %s: %w", name, err)
	}
	return s.observe(ctx, &env), nil
}

// Delete removes an environment, if user is allowed to.
func (s *EnvironmentService) Delete(ctx context.Context, user *domain.User, name string) error {
	if err := domain.ValidateEnvironmentName(name); err != nil {
		return err
	}
	env, err := s.envs.Get(ctx, name)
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

// DeleteExpired removes every environment past its expiry, and returns how many it removed.
func (s *EnvironmentService) DeleteExpired(ctx context.Context) (int, error) {
	all, err := s.envs.List(ctx)
	if err != nil {
		return 0, fmt.Errorf("listing environments: %w", err)
	}
	now, deleted := s.opts.Now(), 0
	var errs []error
	for _, env := range all {
		if env.ExpiresAt.After(now) {
			continue
		}
		err := s.envs.Delete(ctx, env.Name, ExpiryActor)
		switch {
		case err == nil:
			deleted++
			slog.Info("environment expired", "name", env.Name, "owner", env.Owner)
		case !errors.Is(err, domain.ErrEnvironmentNotFound): // someone deleted it first
			errs = append(errs, fmt.Errorf("deleting expired environment %s: %w", env.Name, err))
		}
	}
	return deleted, errors.Join(errs...)
}

// RunExpiry calls DeleteExpired now and then at every interval, until ctx is done.
func (s *EnvironmentService) RunExpiry(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := s.DeleteExpired(ctx); err != nil && ctx.Err() == nil {
			slog.Error("deleting expired environments", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *EnvironmentService) now() time.Time { return s.opts.Now().UTC().Truncate(time.Second) }

// observe returns the view of an environment that exists in Git.
func (s *EnvironmentService) observe(ctx context.Context, env *domain.Environment) *EnvironmentView {
	obs, err := s.cluster.Get(ctx, env.Name)
	if err != nil {
		slog.Warn("reading the cluster", "name", env.Name, "error", err)
	}
	return s.view(ctx, env, obs, err != nil, s.images.check())
}

func (s *EnvironmentService) view(ctx context.Context, env *domain.Environment, obs *Observed, clusterDown bool, check *imageCheck) *EnvironmentView {
	v := &EnvironmentView{Environment: *env, Services: make([]ServiceView, 0, len(env.Services))}
	in := StatusInput{HasFile: true, ClusterDown: clusterDown, Observed: obs}
	for _, svc := range env.Services {
		expected := svc.Image + ":" + svc.Commit
		missing := !check.exists(ctx, svc.Image, svc.Commit)
		in.Expected = append(in.Expected, expected)
		in.ImagesMissing = in.ImagesMissing || missing
		var deployment *Deployment
		if d, ok := obs.deployment(svc.Name); ok {
			deployment = &d
		}
		status, message := ServiceStatus(ServiceInput{
			ClusterDown: clusterDown, Expected: expected, ImageMissing: missing, Deployment: deployment,
		})
		v.Services = append(v.Services, ServiceView{EnvironmentService: svc, Status: status, Message: message})
	}
	v.Status = EnvironmentStatus(in)
	return v
}

func (o *Observed) deployment(name string) (Deployment, bool) {
	if o == nil {
		return Deployment{}, false
	}
	d, ok := o.Deployments[name]
	return d, ok
}

func (s *EnvironmentService) deleting(obs *Observed) *EnvironmentView {
	return &EnvironmentView{
		Environment: domain.Environment{Name: obs.Name, Owner: obs.Owner, Host: obs.Name + "." + s.opts.BaseDomain},
		Status:      StatusDeleting,
		Services:    []ServiceView{},
	}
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
	selected := map[string]bool{}
	for _, sel := range selections {
		selected[sel.Name] = true
	}
	routes := map[string]string{}
	all := make([]*resolved, 0, len(selections))
	for _, sel := range selections {
		svc, err := s.catalog.Get(ctx, sel.Name)
		if err != nil {
			return nil, fmt.Errorf("service %s: %w", sel.Name, err)
		}
		src, err := s.source.Checkout(ctx, svc.Repo, sel.Branch)
		if err != nil {
			return nil, fmt.Errorf("service %s at %s: %w", sel.Name, sel.Branch, err)
		}
		r, err := resolve(src, svc, sel.Branch)
		if err != nil {
			return nil, err
		}
		for _, dep := range r.dependsOn {
			if !selected[dep] {
				return nil, fmt.Errorf("%w: %s needs %s", domain.ErrMissingDependency, sel.Name, dep)
			}
		}
		if route := r.service.Route; route != "" {
			if other, taken := routes[route]; taken {
				return nil, fmt.Errorf("%w: %s and %s both use %s", domain.ErrRouteConflict, other, sel.Name, route)
			}
			routes[route] = sel.Name
		}
		r.service.Host = s.serviceHost(env.Name, sel.Name)
		all = append(all, r)
	}

	// Placeholders last, once every service has been read.
	lookup := func(name string) (string, error) {
		switch name {
		case "ENV_NAME":
			return env.Name, nil
		case "ENV_URL":
			return s.URL(env), nil
		}
		if other, ok := strings.CutPrefix(name, "SERVICE_URL:"); ok {
			if !selected[other] {
				return "", fmt.Errorf("%w: ${%s} needs %s", domain.ErrMissingDependency, name, other)
			}
			return s.HostURL(s.serviceHost(env.Name, other)), nil
		}
		return "", fmt.Errorf("%w ${%s}", errUnknownPlaceholder, name)
	}
	out := make([]domain.EnvironmentService, 0, len(all))
	for _, r := range all {
		expanded, err := expand(r.service.Env, lookup)
		if err != nil {
			return nil, fmt.Errorf("service %s: %w", r.service.Name, err)
		}
		r.service.Env = expanded
		for _, db := range []*domain.Database{r.service.Postgres, r.service.Mongo} {
			if err := expandSeeds(db, lookup); err != nil {
				return nil, fmt.Errorf("service %s: %w", r.service.Name, err)
			}
		}
		out = append(out, *r.service)
	}
	return out, nil
}
