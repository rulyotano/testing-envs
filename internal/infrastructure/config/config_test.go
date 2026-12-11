package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rulyotano/testing-envs/internal/infrastructure/config"
)

func TestLoad(t *testing.T) {
	env := map[string]string{
		"BASE_DOMAIN": "example.test", "GITOPS_REPO": "http://x", "USERS_FILE": "u",
		"JWT_SECRET": "0123456789abcdef0123456789abcdef",
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:8080", cfg.ListenAddr)

	env["JWT_SECRET"] = "short"
	delete(env, "BASE_DOMAIN")
	_, err = config.Load(func(k string) string { return env[k] })
	require.ErrorContains(t, err, "JWT_SECRET must be")
	require.ErrorContains(t, err, "BASE_DOMAIN is not set")
}
