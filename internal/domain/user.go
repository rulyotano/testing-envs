package domain

import (
	"context"
	"fmt"
	"regexp"
)

// Role decides what a user may do.
type Role string

const (
	RoleUser  Role = "user"
	RoleAdmin Role = "admin"
)

// User is someone who can log in.
type User struct {
	Username     string
	PasswordHash string
	Role         Role
}

// CanModify reports whether the user may change or delete an environment.
func (u *User) CanModify(env *Environment) bool {
	return u.Role == RoleAdmin || u.Username == env.Owner
}

var username = regexp.MustCompile(`^[a-z][a-z0-9]{1,29}$`)

// Validate checks a user. The username is also used as a Kubernetes label.
func (u *User) Validate() error {
	if !username.MatchString(u.Username) {
		return fmt.Errorf("%w: username %q must be 2 to 30 lowercase letters and digits, starting with a letter", ErrInvalidInput, u.Username)
	}
	if u.Role != RoleUser && u.Role != RoleAdmin {
		return fmt.Errorf("%w: user %s has unknown role %q", ErrInvalidInput, u.Username, u.Role)
	}
	return nil
}

// UserRepository finds users.
type UserRepository interface {
	Get(ctx context.Context, username string) (*User, error)
}
