package userfile_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rulyotano/testing-envs/internal/domain"
	"github.com/rulyotano/testing-envs/internal/infrastructure/userfile"
)

// A bcrypt hash of "pw".
const hash = "$2a$04$7EqJtq98hPqEX7fNZaFWoOhi5Oq2bYpNRpbBmFf3cT7wrO9w7c5Xm"

func TestLoad(t *testing.T) {
	entry := func(name, role, h string) string {
		return "  - {username: " + name + ", role: " + role + ", passwordHash: '" + h + "'}\n"
	}
	tests := []struct {
		name, content string
		ok            bool
	}{
		{"valid", "users:\n" + entry("alice", "admin", hash), true},
		{"empty", "users: []", false},
		{"unknown field", "users:\n  - {name: alice}", false},
		{"bad role", "users:\n" + entry("alice", "root", hash), false},
		{"plain password", "users:\n" + entry("alice", "user", "pw"), false},
		{"duplicate", "users:\n" + entry("alice", "user", hash) + entry("alice", "admin", hash), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "users.yaml")
			require.NoError(t, os.WriteFile(file, []byte(tt.content), 0o600))
			repo, err := userfile.Load(file)
			if !tt.ok {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			user, err := repo.Get(context.Background(), "alice")
			require.NoError(t, err)
			assert.Equal(t, domain.RoleAdmin, user.Role)
			_, err = repo.Get(context.Background(), "bob")
			require.ErrorIs(t, err, domain.ErrUserNotFound)
		})
	}
	_, err := userfile.Load("/does/not/exist")
	require.Error(t, err)
}
