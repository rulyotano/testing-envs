package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"

	"github.com/go-git/go-billy/v5"
	"go.yaml.in/yaml/v3"

	"github.com/rulyotano/testing-envs/internal/domain"
)

// Callers must validate names before they reach these repositories: they become file paths.

func environmentPath(name string) string { return "envs/" + name + ".yaml" }

// EnvironmentRepository stores each environment as envs/<name>.yaml.
type EnvironmentRepository struct {
	store *Store
}

// NewEnvironmentRepository returns an EnvironmentRepository.
func NewEnvironmentRepository(store *Store) *EnvironmentRepository {
	return &EnvironmentRepository{store: store}
}

// Get implements domain.EnvironmentRepository.
func (r *EnvironmentRepository) Get(ctx context.Context, name string) (*domain.Environment, error) {
	var env *domain.Environment
	err := r.store.read(ctx, func(files billy.Filesystem) (err error) {
		env, err = readEnvironment(files, environmentPath(name))
		return err
	})
	return env, err
}

// List implements domain.EnvironmentRepository.
func (r *EnvironmentRepository) List(ctx context.Context) ([]*domain.Environment, error) {
	var envs []*domain.Environment
	err := r.store.read(ctx, func(files billy.Filesystem) error {
		entries, err := files.ReadDir("envs")
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("listing envs: %w", err)
		}
		for _, entry := range entries {
			if path.Ext(entry.Name()) != ".yaml" {
				continue
			}
			env, err := readEnvironment(files, "envs/"+entry.Name())
			if err != nil {
				return err
			}
			envs = append(envs, env)
		}
		return nil
	})
	return envs, err
}

// Create implements domain.EnvironmentRepository.
func (r *EnvironmentRepository) Create(ctx context.Context, env *domain.Environment, actor string) error {
	file := environmentPath(env.Name)
	content, err := yaml.Marshal(env)
	if err != nil {
		return fmt.Errorf("encoding environment: %w", err)
	}
	return r.store.write(ctx, message(env.Name, "create", actor), actor, func(files billy.Filesystem) (change, error) {
		_, err := files.Stat(file)
		if err == nil {
			return change{}, domain.ErrEnvironmentExists
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return change{}, fmt.Errorf("checking %s: %w", file, err)
		}
		return change{path: file, content: content}, nil
	})
}

// Delete implements domain.EnvironmentRepository.
func (r *EnvironmentRepository) Delete(ctx context.Context, name, actor string) error {
	file := environmentPath(name)
	return r.store.write(ctx, message(name, "delete", actor), actor, func(files billy.Filesystem) (change, error) {
		if _, err := readFile(files, file, domain.ErrEnvironmentNotFound); err != nil {
			return change{}, err
		}
		return change{path: file}, nil
	})
}

func message(name, action, actor string) string {
	return fmt.Sprintf("env(%s): %s by %s", name, action, actor)
}

func readEnvironment(files billy.Filesystem, file string) (*domain.Environment, error) {
	data, err := readFile(files, file, domain.ErrEnvironmentNotFound)
	if err != nil {
		return nil, err
	}
	var env domain.Environment
	if err := yaml.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", file, err)
	}
	return &env, nil
}

// ServiceRepository stores each catalog entry as catalog/<name>.yaml.
type ServiceRepository struct {
	store *Store
}

// NewServiceRepository returns a ServiceRepository.
func NewServiceRepository(store *Store) *ServiceRepository {
	return &ServiceRepository{store: store}
}

// Get implements domain.ServiceRepository.
func (r *ServiceRepository) Get(ctx context.Context, name string) (*domain.Service, error) {
	var svc domain.Service
	err := r.store.read(ctx, func(files billy.Filesystem) error {
		file := "catalog/" + name + ".yaml"
		data, err := readFile(files, file, domain.ErrServiceNotFound)
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal(data, &svc); err != nil {
			return fmt.Errorf("decoding %s: %w", file, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &svc, nil
}
