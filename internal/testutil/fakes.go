// Package testutil holds fakes for tests.
package testutil

import (
	"context"
	"fmt"
	"sort"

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

func (f *Environments) List(context.Context) ([]*domain.Environment, error) {
	return append([]*domain.Environment(nil), f.All...), f.Err
}

func (f *Environments) Create(_ context.Context, env *domain.Environment, _ string) error {
	f.All = append(f.All, env)
	return f.Err
}

func (f *Environments) Update(_ context.Context, env *domain.Environment, _ string) error {
	for i, old := range f.All {
		if old.Name == env.Name {
			f.All[i] = env
			return f.Err
		}
	}
	return domain.ErrEnvironmentNotFound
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

func (f Catalog) List(context.Context) ([]*domain.Service, error) {
	out := make([]*domain.Service, 0, len(f))
	for _, svc := range f {
		out = append(out, &svc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name }) // unsorted on purpose
	return out, nil
}

func (f Catalog) Put(_ context.Context, svc *domain.Service, _ string) error {
	f[svc.Name] = *svc
	return nil
}

func (f Catalog) Delete(_ context.Context, name, _ string) error {
	if _, ok := f[name]; !ok {
		return domain.ErrServiceNotFound
	}
	delete(f, name)
	return nil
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

func (f Sources) Branches(_ context.Context, repoURL string) ([]string, error) {
	var out []string
	for key := range f {
		if len(key) > len(repoURL) && key[:len(repoURL)+1] == repoURL+"@" {
			out = append(out, key[len(repoURL)+1:])
		}
	}
	return out, nil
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

// Cluster is an application.StatusReader. Err, if set, fails every call.
type Cluster struct {
	Observed map[string]*application.Observed
	Err      error
}

func (f *Cluster) Get(_ context.Context, name string) (*application.Observed, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	return f.Observed[name], nil
}

func (f *Cluster) List(context.Context) ([]*application.Observed, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	out := make([]*application.Observed, 0, len(f.Observed))
	for _, obs := range f.Observed {
		out = append(out, obs)
	}
	return out, nil
}

// Registry is an application.ImageRegistry. Every image exists except those in Missing
// ("image:tag"). Err, if set, fails every call. Calls counts the calls.
type Registry struct {
	Missing map[string]bool
	Err     error
	Calls   int
}

func (f *Registry) Exists(_ context.Context, image, tag string) (bool, error) {
	f.Calls++
	if f.Err != nil {
		return false, f.Err
	}
	return !f.Missing[image+":"+tag], nil
}
