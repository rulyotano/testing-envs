// Package userfile loads users from a YAML file.
package userfile

import (
	"bytes"
	"context"
	"fmt"
	"os"

	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/bcrypt"

	"github.com/rulyotano/testing-envs/internal/domain"
)

// Repository implements domain.UserRepository.
type Repository struct {
	users map[string]*domain.User
}

// Load reads a file. Later changes to the file have no effect.
func Load(path string) (*Repository, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path comes from the operator's configuration
	if err != nil {
		return nil, fmt.Errorf("reading users: %w", err)
	}
	var file struct {
		Users []struct {
			Username     string      `yaml:"username"`
			PasswordHash string      `yaml:"passwordHash"`
			Role         domain.Role `yaml:"role"`
		} `yaml:"users"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("decoding users: %w", err)
	}
	repo := &Repository{users: map[string]*domain.User{}}
	for _, u := range file.Users {
		user := &domain.User{Username: u.Username, PasswordHash: u.PasswordHash, Role: u.Role}
		if err := user.Validate(); err != nil {
			return nil, err
		}
		if _, err := bcrypt.Cost([]byte(u.PasswordHash)); err != nil {
			return nil, fmt.Errorf("user %s: password hash is not bcrypt: %w", u.Username, err)
		}
		if repo.users[u.Username] != nil {
			return nil, fmt.Errorf("user %s is listed twice", u.Username)
		}
		repo.users[u.Username] = user
	}
	if len(repo.users) == 0 {
		return nil, fmt.Errorf("%s has no users", path)
	}
	return repo, nil
}

// Get implements domain.UserRepository.
func (r *Repository) Get(_ context.Context, username string) (*domain.User, error) {
	user, ok := r.users[username]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return user, nil
}
