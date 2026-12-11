package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/domain"
	"github.com/rulyotano/testing-envs/internal/testutil"
)

func TestUpdate(t *testing.T) {
	created := now.Add(-48 * time.Hour).Truncate(time.Second)
	old := &domain.Environment{
		Name: "demo", Owner: "alice", Host: "demo.example.test", CreatedAt: created, ExpiresAt: created,
		Services: []domain.EnvironmentService{{Name: "orders", Branch: "main", Commit: "old"}},
	}
	sources := testutil.Sources{
		"orders.git@main":      {configPath: "version: 1\nport: 80\n"},
		"users.git@feature-x":  {configPath: "version: 1\nport: 81\n"},
		"orders.git@not-valid": {configPath: "nope"},
	}
	tests := []struct {
		name     string
		user     domain.User
		env      string
		services []application.ServiceSelection
		want     error
	}{
		{"owner", domain.User{Username: "alice", Role: domain.RoleUser}, "demo", sel("orders", "main", "users", "feature-x"), nil},
		{"admin", domain.User{Username: "root", Role: domain.RoleAdmin}, "demo", sel("orders", "main"), nil},
		{"someone else", domain.User{Username: "bob", Role: domain.RoleUser}, "demo", sel("orders", "main"), domain.ErrForbidden},
		{"missing", domain.User{Username: "alice", Role: domain.RoleUser}, "other", sel("orders", "main"), domain.ErrEnvironmentNotFound},
		{"bad name", domain.User{Username: "alice", Role: domain.RoleUser}, "../x", sel("orders", "main"), domain.ErrInvalidInput},
		{"no services", domain.User{Username: "alice", Role: domain.RoleUser}, "demo", nil, domain.ErrInvalidInput},
		{"bad config", domain.User{Username: "alice", Role: domain.RoleUser}, "demo", sel("orders", "not-valid"), domain.ErrInvalidServiceConfig},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stored := *old
			envs := &testutil.Environments{All: []*domain.Environment{&stored}}
			got, err := newService(envs, sources).Update(context.Background(), &tt.user, tt.env, tt.services)
			require.ErrorIs(t, err, tt.want)
			if tt.want != nil {
				assert.Equal(t, old, envs.All[0], "nothing may change")
				return
			}
			saved := envs.All[0]
			assert.Equal(t, "alice", saved.Owner, "an admin does not take it over")
			assert.Equal(t, created, saved.CreatedAt)
			assert.Equal(t, now.Truncate(time.Second).Add(time.Hour), saved.ExpiresAt, "expiry starts again")
			assert.Equal(t, testutil.Commit, saved.Services[0].Commit, "redeploys the tip of the branch")
			assert.Len(t, saved.Services, len(tt.services))
			assert.Equal(t, saved, &got.Environment)
		})
	}
}

func sel(pairs ...string) []application.ServiceSelection {
	var out []application.ServiceSelection
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, application.ServiceSelection{Name: pairs[i], Branch: pairs[i+1]})
	}
	return out
}

func TestDeleteExpired(t *testing.T) {
	envs := &testutil.Environments{All: []*domain.Environment{
		{Name: "past", ExpiresAt: now.Add(-time.Second)},
		{Name: "exact", ExpiresAt: now},
		{Name: "future", ExpiresAt: now.Add(time.Second)},
	}}
	n, err := newService(envs, nil).DeleteExpired(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	require.Len(t, envs.All, 1)
	assert.Equal(t, "future", envs.All[0].Name)
}

func TestRunExpiry(t *testing.T) {
	envs := &testutil.Environments{All: []*domain.Environment{{Name: "past", ExpiresAt: now.Add(-time.Second)}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// It runs once at start, then returns because ctx is done; a test timeout means it hangs.
	newService(envs, nil).RunExpiry(ctx, time.Hour)
	assert.Empty(t, envs.All)
}
