package presentation_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/domain"
	"github.com/rulyotano/testing-envs/internal/presentation"
	"github.com/rulyotano/testing-envs/internal/testutil"
)

type api struct {
	t      *testing.T
	router http.Handler
	envs   *testutil.Environments
}

func newAPI(t *testing.T) *api {
	t.Helper()
	users := testutil.Users{}
	for name, role := range map[string]domain.Role{"alice": domain.RoleUser, "bob": domain.RoleUser, "admin": domain.RoleAdmin} {
		hash, err := bcrypt.GenerateFromPassword([]byte(name+"-pw"), bcrypt.MinCost)
		require.NoError(t, err)
		users[name] = domain.User{Username: name, PasswordHash: string(hash), Role: role}
	}
	auth, err := application.NewAuthService(users, []byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	envs := &testutil.Environments{}
	svc := application.NewEnvironmentService(envs,
		testutil.Catalog{"orders": {Name: "orders", Repo: "r", Image: "i"}},
		testutil.Sources{"r@main": {".devops/testing-env.yaml": "version: 1\nport: 80\n"}},
		application.EnvironmentOptions{BaseDomain: "example.test", MaxPerUser: 3, TTL: time.Hour})
	return &api{t: t, router: presentation.NewRouter(svc, auth), envs: envs}
}

func (a *api) do(token, method, path, body string) (int, map[string]any) {
	a.t.Helper()
	req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, req)
	var out map[string]any
	if w.Body.Len() > 0 && w.Body.Bytes()[0] == '{' {
		require.NoError(a.t, json.Unmarshal(w.Body.Bytes(), &out))
	}
	return w.Code, out
}

func (a *api) login(user string) string {
	a.t.Helper()
	status, body := a.do("", "POST", "/login", `{"username":"`+user+`","password":"`+user+`-pw"}`)
	require.Equal(a.t, http.StatusOK, status)
	return body["token"].(string)
}

const demo = `{"name":"demo","services":[{"name":"orders","branch":"main"}]}`

func TestEnvironmentLifecycle(t *testing.T) {
	a := newAPI(t)
	alice, bob, admin := a.login("alice"), a.login("bob"), a.login("admin")

	status, body := a.do(alice, "POST", "/environments", demo)
	require.Equal(t, http.StatusCreated, status)
	assert.Equal(t, "http://demo.example.test", body["url"])
	assert.Equal(t, "alice", body["owner"])

	status, body = a.do(bob, "GET", "/environments/demo", "")
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "demo", body["name"])

	status, body = a.do(alice, "POST", "/environments", demo)
	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, "ENV_EXISTS", body["code"])

	status, body = a.do(bob, "DELETE", "/environments/demo", "")
	assert.Equal(t, http.StatusForbidden, status)
	assert.Equal(t, "FORBIDDEN", body["code"])

	status, _ = a.do(admin, "DELETE", "/environments/demo", "")
	assert.Equal(t, http.StatusAccepted, status)
	status, body = a.do(alice, "GET", "/environments/demo", "")
	assert.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, "ENV_NOT_FOUND", body["code"])
}

func TestListFilter(t *testing.T) {
	a := newAPI(t)
	a.envs.All = []*domain.Environment{{Name: "one", Owner: "alice"}, {Name: "two", Owner: "bob"}}
	token := a.login("alice")
	for path, want := range map[string]int{"/environments": 2, "/environments?owner=me": 1} {
		req := httptest.NewRequest("GET", "/api"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, req)
		var list []map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
		assert.Len(t, list, want, path)
	}
}

func TestMe(t *testing.T) {
	a := newAPI(t)
	status, body := a.do(a.login("admin"), "GET", "/me", "")
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, map[string]any{"username": "admin", "role": "admin"}, body)
}

func TestAuthenticationRequired(t *testing.T) {
	a := newAPI(t)
	for _, route := range []string{"GET /me", "GET /environments", "POST /environments", "GET /environments/demo", "DELETE /environments/demo"} {
		method, path, _ := strings.Cut(route, " ")
		for _, token := range []string{"", "bad"} {
			status, body := a.do(token, method, path, "")
			assert.Equal(t, http.StatusUnauthorized, status, route)
			assert.Equal(t, "UNAUTHENTICATED", body["code"])
		}
	}
	status, _ := a.do("", "POST", "/login", `{"username":"alice","password":"x"}`)
	assert.Equal(t, http.StatusUnauthorized, status)
}

func TestBadBodies(t *testing.T) {
	a := newAPI(t)
	token := a.login("alice")
	for _, body := range []string{"", "{", `{"unknown":"demo"}`, `{"name":"` + strings.Repeat("x", 70<<10) + `"}`} {
		status, out := a.do(token, "POST", "/environments", body)
		assert.Equal(t, http.StatusBadRequest, status)
		assert.Equal(t, "INVALID_INPUT", out["code"])
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrInvalidInput, 400, "INVALID_INPUT"},
		{domain.ErrUnauthenticated, 401, "UNAUTHENTICATED"},
		{domain.ErrForbidden, 403, "FORBIDDEN"},
		{domain.ErrEnvironmentNotFound, 404, "ENV_NOT_FOUND"},
		{domain.ErrServiceNotFound, 404, "SERVICE_NOT_FOUND"},
		{domain.ErrEnvironmentExists, 409, "ENV_EXISTS"},
		{domain.ErrEnvironmentLimit, 409, "ENV_LIMIT_REACHED"},
		{domain.ErrConflict, 409, "CONFLICT"},
		{domain.ErrBranchNotFound, 422, "BRANCH_NOT_FOUND"},
		{domain.ErrInvalidServiceConfig, 422, "INVALID_SERVICE_CONFIG"},
		{domain.ErrMissingDependency, 422, "MISSING_DEPENDENCY"},
		{domain.ErrRouteConflict, 422, "ROUTE_CONFLICT"},
		{domain.ErrGitUnavailable, 502, "GIT_UNAVAILABLE"},
		{errors.New("secret detail"), 500, "INTERNAL"},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			a := newAPI(t)
			token := a.login("alice")
			a.envs.Err = errors.Join(errors.New("secret detail"), tt.err)
			status, body := a.do(token, "GET", "/environments", "")
			assert.Equal(t, tt.status, status)
			assert.Equal(t, tt.code, body["code"])
			if tt.status >= 500 {
				assert.NotContains(t, body["error"], "secret")
			}
		})
	}
}
