package git_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rulyotano/testing-envs/internal/domain"
	"github.com/rulyotano/testing-envs/internal/infrastructure/git"
)

var ctx = context.Background()

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...) //nolint:gosec // arguments come from the tests
	cmd.Dir = dir
	// Ignore the configuration of the machine that runs the tests.
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

// newRemote returns the path of a bare repository whose main branch has the given files.
func newRemote(t *testing.T, files map[string]string) string {
	t.Helper()
	work, bare := t.TempDir(), filepath.Join(t.TempDir(), "remote.git")
	run(t, work, "init", "-q", "-b", "main")
	for name, content := range files {
		file := filepath.Join(work, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o750))
		require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	}
	run(t, work, "add", "-A")
	run(t, work, "commit", "-qm", "init")
	run(t, work, "clone", "-q", "--bare", work, bare)
	return bare
}

func environments(remote string) *git.EnvironmentRepository {
	return git.NewEnvironmentRepository(git.NewStore(remote, git.Credentials{}))
}

func TestEnvironmentLifecycle(t *testing.T) {
	remote := newRemote(t, map[string]string{"envs/.gitkeep": ""})
	repo := environments(remote)
	at := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	env := &domain.Environment{
		Name: "null", Owner: "alice", Host: "null.example.test", CreatedAt: at, ExpiresAt: at.Add(time.Hour),
		Services: []domain.EnvironmentService{{
			Name: "orders", Branch: "1.0", Commit: strings.Repeat("1", 40), Image: "reg/orders", Port: 80,
			Env:      map[string]string{"A": "true", "B": "line\nline: 2\n"},
			Postgres: &domain.Database{Seed: map[string]string{"01.sql": "SELECT '{{ x }}';\n"}},
			Mongo:    &domain.Database{Seed: map[string]string{}},
		}},
	}
	require.NoError(t, repo.Create(ctx, env, "alice"))
	assert.Equal(t, "alice env(null): create by alice", run(t, remote, "log", "-1", "--format=%an %s", "main"))

	// A second instance sees exactly what was written.
	got, err := environments(remote).Get(ctx, "null")
	require.NoError(t, err)
	assert.Equal(t, env, got)
	// Helm needs strings here, not null or a number, and a non-empty map for an unseeded database.
	file := run(t, remote, "show", "main:envs/null.yaml")
	assert.Contains(t, file, `name: "null"`)
	assert.Contains(t, file, `commit: "1111`)
	assert.Contains(t, file, "seed: {}")

	require.ErrorIs(t, repo.Create(ctx, env, "bob"), domain.ErrEnvironmentExists)

	changed := *env
	changed.Services = nil
	require.NoError(t, repo.Update(ctx, &changed, "admin"))
	assert.Equal(t, "admin env(null): update by admin", run(t, remote, "log", "-1", "--format=%an %s", "main"))
	got, err = environments(remote).Get(ctx, "null")
	require.NoError(t, err)
	assert.Empty(t, got.Services)
	missing := changed
	missing.Name = "other"
	require.ErrorIs(t, repo.Update(ctx, &missing, "admin"), domain.ErrEnvironmentNotFound)

	require.NoError(t, repo.Delete(ctx, "null", "alice"))
	require.ErrorIs(t, repo.Delete(ctx, "null", "alice"), domain.ErrEnvironmentNotFound)
	_, err = repo.Get(ctx, "null")
	require.ErrorIs(t, err, domain.ErrEnvironmentNotFound)
	list, err := repo.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestListWithoutDirectory(t *testing.T) {
	list, err := environments(newRemote(t, map[string]string{"README": "x"})).List(ctx)
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestTwoInstances(t *testing.T) {
	remote := newRemote(t, map[string]string{"README": "x"})
	a, b := environments(remote), environments(remote)
	for _, r := range []*git.EnvironmentRepository{a, b} { // both now have a clone that will be stale
		_, err := r.List(ctx)
		require.NoError(t, err)
	}
	require.NoError(t, a.Create(ctx, &domain.Environment{Name: "one"}, "alice"))
	require.ErrorIs(t, b.Create(ctx, &domain.Environment{Name: "one"}, "bob"), domain.ErrEnvironmentExists)
	require.NoError(t, b.Create(ctx, &domain.Environment{Name: "two"}, "bob"))

	list, err := environments(remote).List(ctx)
	require.NoError(t, err)
	assert.Len(t, list, 2)
}

func TestConcurrentWritersLoseNothing(t *testing.T) {
	remote := newRemote(t, map[string]string{"README": "x"})
	const writers = 4
	errs := make([]error, writers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = environments(remote).Create(ctx, &domain.Environment{Name: fmt.Sprintf("env%d", i)}, "alice")
		}()
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		if err == nil {
			saved++
		} else {
			require.ErrorIs(t, err, domain.ErrConflict)
		}
	}
	list, err := environments(remote).List(ctx)
	require.NoError(t, err)
	assert.Len(t, list, saved, "every reported success must be stored, and nothing else")
	assert.NotZero(t, saved)
}

func TestRejectedPushIsRetried(t *testing.T) {
	remote := newRemote(t, map[string]string{"README": "x"})
	// Reject the first push only.
	hook := "#!/bin/sh\n[ -e hook-ran ] && exit 0\ntouch hook-ran\nexit 1\n"
	require.NoError(t, os.WriteFile(filepath.Join(remote, "hooks", "pre-receive"), []byte(hook), 0o700)) //nolint:gosec // hooks must be executable
	repo := environments(remote)
	require.NoError(t, repo.Create(ctx, &domain.Environment{Name: "one"}, "alice"))
	list, err := environments(remote).List(ctx)
	require.NoError(t, err)
	assert.Len(t, list, 1)
	assert.FileExists(t, filepath.Join(remote, "hook-ran"))
}

func TestPushAlwaysRejected(t *testing.T) {
	remote := newRemote(t, map[string]string{"README": "x"})
	require.NoError(t, os.WriteFile(filepath.Join(remote, "hooks", "pre-receive"), []byte("#!/bin/sh\nexit 1\n"), 0o700)) //nolint:gosec // hooks must be executable
	repo := environments(remote)
	require.ErrorIs(t, repo.Create(ctx, &domain.Environment{Name: "one"}, "alice"), domain.ErrConflict)
	_, err := repo.Get(ctx, "one")
	require.ErrorIs(t, err, domain.ErrEnvironmentNotFound, "the failed write must not be visible")
}

func TestUnavailable(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.git")
	_, err := environments(missing).List(ctx)
	require.ErrorIs(t, err, domain.ErrGitUnavailable)
	_, err = git.NewSourceControl(git.Credentials{}).Checkout(ctx, missing, "main")
	require.ErrorIs(t, err, domain.ErrGitUnavailable)
}

func TestServiceRepository(t *testing.T) {
	remote := newRemote(t, map[string]string{"catalog/orders.yaml": "name: orders\nrepo: r\nimage: i\n"})
	repo := git.NewServiceRepository(git.NewStore(remote, git.Credentials{}))
	got, err := repo.Get(ctx, "orders")
	require.NoError(t, err)
	assert.Equal(t, &domain.Service{Name: "orders", Repo: "r", Image: "i"}, got)
	_, err = repo.Get(ctx, "nope")
	require.ErrorIs(t, err, domain.ErrServiceNotFound)

	users := &domain.Service{Name: "users", Repo: "http://git/users.git", Image: "reg/users"}
	require.NoError(t, repo.Put(ctx, users, "admin"))
	assert.Equal(t, "admin catalog(users): save by admin", run(t, remote, "log", "-1", "--format=%an %s", "main"))
	all, err := git.NewServiceRepository(git.NewStore(remote, git.Credentials{})).List(ctx)
	require.NoError(t, err)
	assert.ElementsMatch(t, []*domain.Service{got, users}, all)

	require.NoError(t, repo.Delete(ctx, "orders", "admin"))
	require.ErrorIs(t, repo.Delete(ctx, "orders", "admin"), domain.ErrServiceNotFound)
	all, err = repo.List(ctx)
	require.NoError(t, err)
	assert.Equal(t, []*domain.Service{users}, all)
}

func TestCheckout(t *testing.T) {
	remote := newRemote(t, map[string]string{"dir/a.txt": "hello"})
	run(t, remote, "branch", "feature/x", "main")
	src := git.NewSourceControl(git.Credentials{})
	for _, branch := range []string{"main", "feature/x"} {
		got, err := src.Checkout(ctx, remote, branch)
		require.NoError(t, err)
		assert.Equal(t, run(t, remote, "rev-parse", branch), got.Commit())
		data, err := got.ReadFile("dir/a.txt", 5)
		require.NoError(t, err)
		assert.Equal(t, "hello", string(data))
		_, err = got.ReadFile("dir/a.txt", 4)
		require.ErrorIs(t, err, domain.ErrInvalidServiceConfig)
		_, err = got.ReadFile("nope", 5)
		require.ErrorIs(t, err, domain.ErrFileNotFound)
	}
	_, err := src.Checkout(ctx, remote, "nope")
	require.ErrorIs(t, err, domain.ErrBranchNotFound)

	run(t, remote, "tag", "v1", "main")
	branches, err := src.Branches(ctx, remote)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"main", "feature/x"}, branches)
}

func TestCheckoutRewritesURLs(t *testing.T) {
	remote := newRemote(t, map[string]string{"a.txt": "hello"})
	src := git.NewSourceControl(git.Credentials{},
		git.Rewrite{From: "http://other.example.test/", To: "/nowhere/"},
		git.Rewrite{From: "http://git.example.test/dev/", To: filepath.Dir(remote) + "/"},
	)
	got, err := src.Checkout(ctx, "http://git.example.test/dev/remote.git", "main")
	require.NoError(t, err)
	assert.Equal(t, run(t, remote, "rev-parse", "main"), got.Commit())
	branches, err := src.Branches(ctx, "http://git.example.test/dev/remote.git")
	require.NoError(t, err)
	assert.Equal(t, []string{"main"}, branches)
}

func TestCredentialsStayOnTheirServer(t *testing.T) {
	creds := git.Credentials{BaseURL: "https://git.example.test/ops.git", Username: "u", Token: "t"}
	assert.NotNil(t, creds.For("https://git.example.test/other.git"))
	for _, url := range []string{
		"https://evil.example.test/x.git", "http://git.example.test/x.git",
		"https://git.example.test:444/x.git", "https://git.example.test@evil.test/x.git", "/tmp/x.git",
	} {
		assert.Nil(t, creds.For(url), url)
	}
}
