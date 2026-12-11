package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/domain"
	"github.com/rulyotano/testing-envs/internal/testutil"
)

var admin = &domain.User{Username: "root", Role: domain.RoleAdmin}

func newCatalog() (*application.CatalogService, testutil.Catalog) {
	catalog := testutil.Catalog{
		"orders": {Name: "orders", Repo: "orders.git", Image: "reg/orders"},
		"users":  {Name: "users", Repo: "users.git", Image: "reg/users"},
	}
	sources := testutil.Sources{"orders.git@main": {}, "orders.git@b-feature": {}}
	return application.NewCatalogService(catalog, sources), catalog
}

func TestCatalogRead(t *testing.T) {
	svc, _ := newCatalog()
	ctx := context.Background()
	all, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Equal(t, "orders", all[0].Name, "sorted")

	branches, err := svc.Branches(ctx, "orders")
	require.NoError(t, err)
	assert.Equal(t, []string{"b-feature", "main"}, branches)
	_, err = svc.Branches(ctx, "nope")
	require.ErrorIs(t, err, domain.ErrServiceNotFound)
	_, err = svc.Branches(ctx, "../x")
	require.ErrorIs(t, err, domain.ErrInvalidInput)
}

func TestCatalogPut(t *testing.T) {
	valid := domain.Service{Name: "hello", Repo: "https://git.example.test/team/hello.git", Image: "registry.example.test:5000/team/hello"}
	tests := []struct {
		name string
		user *domain.User
		edit func(*domain.Service)
		want error
	}{
		{"valid", admin, func(*domain.Service) {}, nil},
		{"Docker Hub image", admin, func(s *domain.Service) { s.Image = "nginx" }, nil},
		{"not an admin", alice, func(*domain.Service) {}, domain.ErrForbidden},
		{"bad name", admin, func(s *domain.Service) { s.Name = "../x" }, domain.ErrInvalidInput},
		{"reserved name", admin, func(s *domain.Service) { s.Name = "rabbitmq" }, domain.ErrInvalidInput},
		{"repo not http", admin, func(s *domain.Service) { s.Repo = "file:///etc" }, domain.ErrInvalidInput},
		{"repo with credentials", admin, func(s *domain.Service) { s.Repo = "https://u:p@git.example.test/x.git" }, domain.ErrInvalidInput},
		{"image with tag", admin, func(s *domain.Service) { s.Image = "reg/hello:latest" }, domain.ErrInvalidInput},
		{"image uppercase", admin, func(s *domain.Service) { s.Image = "reg/Hello" }, domain.ErrInvalidInput},
		{"image injection", admin, func(s *domain.Service) { s.Image = "reg/x\n- evil" }, domain.ErrInvalidInput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, catalog := newCatalog()
			in := valid
			tt.edit(&in)
			err := svc.Put(context.Background(), tt.user, &in)
			require.ErrorIs(t, err, tt.want)
			_, saved := catalog[in.Name]
			assert.Equal(t, tt.want == nil, saved)
		})
	}
}

func TestCatalogDelete(t *testing.T) {
	svc, catalog := newCatalog()
	ctx := context.Background()
	require.ErrorIs(t, svc.Delete(ctx, alice, "orders"), domain.ErrForbidden)
	require.NoError(t, svc.Delete(ctx, admin, "orders"))
	assert.NotContains(t, catalog, "orders")
	require.ErrorIs(t, svc.Delete(ctx, admin, "orders"), domain.ErrServiceNotFound)
}
