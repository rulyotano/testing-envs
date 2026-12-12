package config_test

import (
	"os"
	"path/filepath"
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

func TestLoadJWTSecretFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(path, []byte("0123456789abcdef0123456789abcdef\n"), 0o600))
	env := map[string]string{
		"BASE_DOMAIN": "example.test", "GITOPS_REPO": "http://x", "USERS_FILE": "u", "JWT_SECRET_FILE": path,
	}
	get := func(k string) string { return env[k] }

	cfg, err := config.Load(get)
	require.NoError(t, err)
	assert.Equal(t, "0123456789abcdef0123456789abcdef", cfg.JWTSecret)

	env["JWT_SECRET"] = "0123456789abcdef0123456789abcdef"
	_, err = config.Load(get)
	require.ErrorContains(t, err, "not both")

	delete(env, "JWT_SECRET")
	env["JWT_SECRET_FILE"] = filepath.Join(t.TempDir(), "missing")
	_, err = config.Load(get)
	require.ErrorContains(t, err, "reading JWT_SECRET_FILE")

	delete(env, "JWT_SECRET_FILE")
	_, err = config.Load(get)
	require.ErrorContains(t, err, "JWT_SECRET is not set")
}

func TestLoadGitURLRewrite(t *testing.T) {
	env := map[string]string{
		"BASE_DOMAIN": "example.test", "GITOPS_REPO": "http://x", "USERS_FILE": "u",
		"JWT_SECRET": "0123456789abcdef0123456789abcdef",
	}
	get := func(k string) string { return env[k] }
	tests := []struct {
		name    string
		value   string
		want    []config.URLRewrite
		wantErr bool
	}{
		{"unset", "", nil, false},
		{"one", "http://localhost:3000/=http://gitea:3000/", []config.URLRewrite{{From: "http://localhost:3000/", To: "http://gitea:3000/"}}, false},
		{"two", "a=b, c=d", []config.URLRewrite{{From: "a", To: "b"}, {From: "c", To: "d"}}, false},
		{"no equals", "http://localhost:3000/", nil, true},
		{"empty target", "a=", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env["GIT_URL_REWRITE"] = tt.value
			cfg, err := config.Load(get)
			if tt.wantErr {
				require.ErrorContains(t, err, "GIT_URL_REWRITE")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.GitURLRewrites)
		})
	}
}
