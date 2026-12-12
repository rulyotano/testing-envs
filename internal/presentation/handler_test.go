package presentation_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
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
	catalog := testutil.Catalog{"orders": {Name: "orders", Repo: "r", Image: "i"}}
	sources := testutil.Sources{"r@main": {".devops/testing-env.yaml": "version: 1\nport: 80\n"}}
	svc := application.NewEnvironmentService(envs, catalog, sources, &testutil.Cluster{}, &testutil.Registry{},
		application.EnvironmentOptions{BaseDomain: "example.test", MaxPerUser: 3, TTL: time.Hour})
	router := presentation.NewRouter(svc, application.NewCatalogService(catalog, sources), auth)
	return &api{t: t, router: router, envs: envs}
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
	assert.Equal(t, "Pending", body["status"])
	assert.Equal(t, "Pending", body["services"].([]any)[0].(map[string]any)["status"])

	status, _ = a.do(bob, "PUT", "/environments/demo", `{"services":[{"name":"orders","branch":"main"}]}`)
	assert.Equal(t, http.StatusForbidden, status)
	status, body = a.do(alice, "PUT", "/environments/demo", `{"services":[{"name":"orders","branch":"main"}]}`)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "demo", body["name"])
	status, body = a.do(alice, "PUT", "/environments/demo", `{"services":[{"name":"orders","branch":"nope"}]}`)
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Equal(t, "BRANCH_NOT_FOUND", body["code"])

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
	for _, route := range []string{
		"GET /me", "GET /environments", "POST /environments", "GET /environments/demo", "PUT /environments/demo",
		"DELETE /environments/demo", "GET /services", "GET /services/orders/branches", "PUT /services/orders",
		"DELETE /services/orders",
	} {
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
		{domain.ErrEnvironmentDeleting, 409, "ENV_DELETING"},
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

func TestServices(t *testing.T) {
	a := newAPI(t)
	alice, admin := a.login("alice"), a.login("admin")
	hello := `{"repo":"http://git.example.test/hello.git","image":"reg.example.test/hello"}`

	status, _ := a.do(alice, "PUT", "/services/hello", hello)
	assert.Equal(t, http.StatusForbidden, status)
	status, body := a.do(admin, "PUT", "/services/hello", hello)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "hello", body["name"])
	status, body = a.do(admin, "PUT", "/services/hello", `{"repo":"file:///etc","image":"x"}`)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "INVALID_INPUT", body["code"])

	list := a.list(alice, "/services")
	require.Len(t, list, 2)
	assert.Equal(t, "hello", list[0]["name"])

	req := httptest.NewRequest("GET", "/api/services/orders/branches", nil)
	req.Header.Set("Authorization", "Bearer "+alice)
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, req)
	assert.JSONEq(t, `["main"]`, w.Body.String())

	status, _ = a.do(alice, "DELETE", "/services/hello", "")
	assert.Equal(t, http.StatusForbidden, status)
	status, _ = a.do(admin, "DELETE", "/services/hello", "")
	assert.Equal(t, http.StatusNoContent, status)
	status, body = a.do(admin, "DELETE", "/services/hello", "")
	assert.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, "SERVICE_NOT_FOUND", body["code"])
}

func (a *api) list(token, path string) []map[string]any {
	a.t.Helper()
	req := httptest.NewRequest("GET", "/api"+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, req)
	require.Equal(a.t, http.StatusOK, w.Code)
	var out []map[string]any
	require.NoError(a.t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func TestDocsArePublic(t *testing.T) {
	a := newAPI(t)
	for path, contentType := range map[string]string{"/openapi.yaml": "application/yaml", "/docs": "text/html; charset=utf-8"} {
		req := httptest.NewRequest("GET", "/api"+path, nil)
		w := httptest.NewRecorder()
		a.router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code, path)
		assert.Equal(t, contentType, w.Header().Get("Content-Type"), path)
	}
}

// The spec is written by hand, so check that it lists exactly the routes that exist.
func TestOpenAPIMatchesRouter(t *testing.T) {
	var spec struct {
		Servers []struct{ URL string }
		Paths   map[string]map[string]any
	}
	require.NoError(t, yaml.Unmarshal(presentation.OpenAPISpec, &spec))
	require.Len(t, spec.Servers, 1)
	documented := map[string]bool{}
	for path, ops := range spec.Paths {
		for method := range ops {
			if method != "parameters" {
				documented[strings.ToUpper(method)+" "+spec.Servers[0].URL+path] = true
			}
		}
	}
	routed := map[string]bool{}
	routes, ok := newAPI(t).router.(chi.Routes)
	require.True(t, ok)
	require.NoError(t, chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if route != "/api/openapi.yaml" && route != "/api/docs" {
			routed[method+" "+route] = true
		}
		return nil
	}))
	assert.Equal(t, routed, documented)
}

func TestWithWeb(t *testing.T) {
	dir := fstest.MapFS{
		"index.html":         {Data: []byte("<html>app</html>")},
		"assets/app-1a2b.js": {Data: []byte("console.log(1)")},
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("api")) })
	h := presentation.WithWeb(api, dir)

	tests := []struct {
		name, method, path, body, cache string
		status                          int
	}{
		{"api", http.MethodPost, "/api/login", "api", "", http.StatusOK},
		{"root", http.MethodGet, "/", "<html>app</html>", "no-cache", http.StatusOK},
		{"app route", http.MethodGet, "/environments/demo", "<html>app</html>", "no-cache", http.StatusOK},
		{"asset", http.MethodGet, "/assets/app-1a2b.js", "console.log(1)", "public, max-age=31536000, immutable", http.StatusOK},
		{"directory", http.MethodGet, "/assets/", "<html>app</html>", "no-cache", http.StatusOK},
		{"escape", http.MethodGet, "/../../etc/passwd", "", "", http.StatusBadRequest},
		{"post outside api", http.MethodPost, "/environments", "", "", http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			assert.Equal(t, tt.status, rec.Code)
			if tt.body != "" {
				assert.Equal(t, tt.body, rec.Body.String())
			}
			assert.Equal(t, tt.cache, rec.Header().Get("Cache-Control"))
		})
	}
}
