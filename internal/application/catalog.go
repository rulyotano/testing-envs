package application

import (
	"context"
	"fmt"
	"sort"

	"github.com/rulyotano/testing-envs/internal/domain"
)

// CatalogService manages the services that environments can include.
type CatalogService struct {
	catalog domain.ServiceRepository
	source  SourceControl
}

// NewCatalogService returns a CatalogService.
func NewCatalogService(catalog domain.ServiceRepository, source SourceControl) *CatalogService {
	return &CatalogService{catalog: catalog, source: source}
}

// List returns every service, sorted by name.
func (s *CatalogService) List(ctx context.Context) ([]*domain.Service, error) {
	all, err := s.catalog.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing services: %w", err)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all, nil
}

// Branches returns the branches of a service's repository, sorted.
func (s *CatalogService) Branches(ctx context.Context, name string) ([]string, error) {
	if err := domain.ValidateServiceName(name); err != nil {
		return nil, err
	}
	svc, err := s.catalog.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	branches, err := s.source.Branches(ctx, svc.Repo)
	if err != nil {
		return nil, fmt.Errorf("listing branches of %s: %w", name, err)
	}
	sort.Strings(branches)
	return branches, nil
}

// Put creates or replaces a service. Only admins may.
func (s *CatalogService) Put(ctx context.Context, user *domain.User, svc *domain.Service) error {
	if user.Role != domain.RoleAdmin {
		return fmt.Errorf("%w: only admins may change the catalog", domain.ErrForbidden)
	}
	if err := svc.Validate(); err != nil {
		return err
	}
	if err := s.catalog.Put(ctx, svc, user.Username); err != nil {
		return fmt.Errorf("saving service %s: %w", svc.Name, err)
	}
	return nil
}

// Delete removes a service. Running environments keep it. Only admins may.
func (s *CatalogService) Delete(ctx context.Context, user *domain.User, name string) error {
	if user.Role != domain.RoleAdmin {
		return fmt.Errorf("%w: only admins may change the catalog", domain.ErrForbidden)
	}
	if err := domain.ValidateServiceName(name); err != nil {
		return err
	}
	if err := s.catalog.Delete(ctx, name, user.Username); err != nil {
		return fmt.Errorf("deleting service %s: %w", name, err)
	}
	return nil
}
