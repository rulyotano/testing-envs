package config_test

import (
	"testing"
	"time"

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
	assert.Equal(t, "argocd", cfg.ArgoCDNamespace)
	assert.Equal(t, 10*time.Minute, cfg.ExpiryInterval)

	env["EXPIRY_INTERVAL"] = "30s"
	cfg, err = config.Load(func(k string) string { return env[k] })
	require.NoError(t, err)
	assert.Equal(t, 30*time.Second, cfg.ExpiryInterval)

	env["EXPIRY_INTERVAL"] = "soon"
	_, err = config.Load(func(k string) string { return env[k] })
	require.ErrorContains(t, err, "EXPIRY_INTERVAL")
	delete(env, "EXPIRY_INTERVAL")

	env["JWT_SECRET"] = "short"
	delete(env, "BASE_DOMAIN")
	_, err = config.Load(func(k string) string { return env[k] })
	require.ErrorContains(t, err, "JWT_SECRET must be")
	require.ErrorContains(t, err, "BASE_DOMAIN is not set")
}
