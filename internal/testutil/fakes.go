// Package testutil holds fakes for tests.
package testutil

import (
	"context"
	"fmt"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/domain"
)

// Environments is an in-memory domain.EnvironmentRepository. Err, if set, fails every call.
type Environments struct {
	All []*domain.Environment
	Err error
}

func (f *Environments) Get(_ context.Context, name string) (*domain.Environment, error) {
	for _, env := range f.All {
		if env.Name == name {
			return env, f.Err
		}
	}
	return nil, domain.ErrEnvironmentNotFound
}

func (f *Environments) List(context.Context) ([]*domain.Environment, error) { return f.All, f.Err }

func (f *Environments) Create(_ context.Context, env *domain.Environment, _ string) error {
	f.All = append(f.All, env)
	return f.Err
}

func (f *Environments) Delete(_ context.Context, name, _ string) error {
	for i, env := range f.All {
		if env.Name == name {
			f.All = append(f.All[:i], f.All[i+1:]...)
			return f.Err
		}
	}
	return domain.ErrEnvironmentNotFound
}

// Catalog is an in-memory domain.ServiceRepository.
type Catalog map[string]domain.Service

func (f Catalog) Get(_ context.Context, name string) (*domain.Service, error) {
	svc, ok := f[name]
	if !ok {
		return nil, domain.ErrServiceNotFound
	}
	return &svc, nil
}

// Users is an in-memory domain.UserRepository.
type Users map[string]domain.User

func (f Users) Get(_ context.Context, username string) (*domain.User, error) {
	user, ok := f[username]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return &user, nil
}

// Sources is an application.SourceControl. Keys are "repo@branch".
type Sources map[string]Files

func (f Sources) Checkout(_ context.Context, repoURL, branch string) (application.Source, error) {
	files, ok := f[repoURL+"@"+branch]
	if !ok {
		return nil, domain.ErrBranchNotFound
	}
	return files, nil
}

// Files is an application.Source. Keys are paths.
type Files map[string]string

// Commit is the commit of every fake source.
const Commit = "0123456789012345678901234567890123456789"

func (f Files) Commit() string { return Commit }

func (f Files) ReadFile(path string, maxBytes int64) ([]byte, error) {
	data, ok := f[path]
	if !ok {
		return nil, domain.ErrFileNotFound
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: too large", domain.ErrInvalidServiceConfig)
	}
	return []byte(data), nil
}
