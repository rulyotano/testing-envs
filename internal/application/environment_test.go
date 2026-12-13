package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/domain"
	"github.com/rulyotano/testing-envs/internal/testutil"
)

const configPath = ".devops/testing-env.yaml"

var (
	alice = &domain.User{Username: "alice", Role: domain.RoleUser}
	now   = time.Date(2026, 1, 10, 9, 0, 0, 5, time.UTC)
)

func newService(envs *testutil.Environments, sources testutil.Sources) *application.EnvironmentService {
	return newServiceWith(envs, sources, &testutil.Cluster{}, &testutil.Registry{})
}

func newServiceWith(envs *testutil.Environments, sources testutil.Sources, cluster *testutil.Cluster, registry *testutil.Registry) *application.EnvironmentService {
	catalog := testutil.Catalog{
		"orders": {Name: "orders", Repo: "orders.git", Image: "reg/orders"},
		"users":  {Name: "users", Repo: "users.git", Image: "reg/users"},
	}
	return application.NewEnvironmentService(envs, catalog, sources, cluster, registry, application.EnvironmentOptions{
		BaseDomain: "example.test", BasePort: "8088", MaxPerUser: 2, TTL: time.Hour,
		Now: func() time.Time { return now },
	})
}

func one(config string) testutil.Sources {
	return testutil.Sources{"orders.git@main": {configPath: config}}
}

func request(names ...string) application.CreateEnvironmentRequest {
	req := application.CreateEnvironmentRequest{Name: "demo"}
	for _, n := range names {
		req.Services = append(req.Services, application.ServiceSelection{Name: n, Branch: "main"})
	}
	return req
}

func TestCreate(t *testing.T) {
	envs := &testutil.Environments{}
	sources := testutil.Sources{
		"orders.git@main": {
			configPath: `
version: 1
port: 8080
healthPath: /health
route: /api
dependsOn: [users]
env: {SELF: "${ENV_URL}/api", NAME: "${ENV_NAME}", PRICE: "$5", USERS: "${SERVICE_URL:users}/v1"}
postgres: {seed: [db/01.sql]}
rabbitmq: true
`,
			"db/01.sql": "SELECT '${ENV_NAME}', '${HOME}';",
		},
		"users.git@main": {configPath: "version: 1\nport: 80\nmongo: {}\n"},
	}
	view, err := newService(envs, sources).Create(context.Background(), alice, request("orders", "users"))
	require.NoError(t, err)
	assert.Equal(t, application.StatusPending, view.Status)
	got := &view.Environment
	assert.Equal(t, &domain.Environment{
		Name: "demo", Owner: "alice", Host: "demo.example.test",
		CreatedAt: now.Truncate(time.Second), ExpiresAt: now.Truncate(time.Second).Add(time.Hour),
		Services: []domain.EnvironmentService{
			{
				Name: "orders", Branch: "main", Commit: testutil.Commit, Image: "reg/orders", Port: 8080,
				HealthPath: "/health", Route: "/api", RabbitMQ: true, Host: "demo-orders.example.test",
				Env: map[string]string{
					"SELF": "http://demo.example.test:8088/api", "NAME": "demo", "PRICE": "$5",
					"USERS": "http://demo-users.example.test:8088/v1",
				},
				Postgres: &domain.Database{Seed: map[string]string{"01.sql": "SELECT 'demo', '${HOME}';"}},
			},
			{
				Name: "users", Branch: "main", Commit: testutil.Commit, Image: "reg/users", Port: 80,
				Host: "demo-users.example.test",
				Env:  map[string]string{}, Mongo: &domain.Database{Seed: map[string]string{}},
			},
		},
	}, got)
	assert.Equal(t, []*domain.Environment{got}, envs.All)
	for _, s := range view.Services {
		assert.Equal(t, application.StatusPending, s.Status)
	}
}

func TestCreateErrors(t *testing.T) {
	const ok = "version: 1\nport: 80\n"
	tests := []struct {
		name    string
		envs    []*domain.Environment
		sources testutil.Sources
		req     application.CreateEnvironmentRequest
		want    error
	}{
		{"bad name", nil, one(ok), application.CreateEnvironmentRequest{Name: "../x"}, domain.ErrInvalidInput},
		{"no services", nil, one(ok), request(), domain.ErrInvalidInput},
		{"service twice", nil, one(ok), request("orders", "orders"), domain.ErrInvalidInput},
		{"bad service name", nil, one(ok), request("../orders"), domain.ErrInvalidInput},
		{"no branch", nil, one(ok), application.CreateEnvironmentRequest{Name: "demo", Services: []application.ServiceSelection{{Name: "orders"}}}, domain.ErrInvalidInput},
		{"exists", []*domain.Environment{{Name: "demo"}}, one(ok), request("orders"), domain.ErrEnvironmentExists},
		{"limit", []*domain.Environment{{Name: "a", Owner: "alice"}, {Name: "b", Owner: "alice"}}, one(ok), request("orders"), domain.ErrEnvironmentLimit},
		{"others do not count", []*domain.Environment{{Name: "a", Owner: "bob"}, {Name: "b", Owner: "bob"}}, one(ok), request("orders"), nil},
		{"unknown service", nil, one(ok), request("nope"), domain.ErrServiceNotFound},
		{"unknown branch", nil, testutil.Sources{}, request("orders"), domain.ErrBranchNotFound},
		{"missing dependency", nil, one(ok + "dependsOn: [users]"), request("orders"), domain.ErrMissingDependency},
		{"route conflict", nil, testutil.Sources{
			"orders.git@main": {configPath: ok + "route: /x"},
			"users.git@main":  {configPath: ok + "route: /x"},
		}, request("orders", "users"), domain.ErrRouteConflict},
		{"url of a service not selected", nil, one(ok + "env: {U: \"${SERVICE_URL:users}\"}"), request("orders"), domain.ErrMissingDependency},
		{"seed with the url of a service not selected", nil, testutil.Sources{
			"orders.git@main": {configPath: ok + "postgres: {seed: [a.sql]}", "a.sql": "-- ${SERVICE_URL:users}"},
		}, request("orders"), domain.ErrMissingDependency},
		{"own url", nil, one(ok + "env: {U: \"${SERVICE_URL:orders}\"}"), request("orders"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envs := &testutil.Environments{All: tt.envs}
			_, err := newService(envs, tt.sources).Create(context.Background(), alice, tt.req)
			require.ErrorIs(t, err, tt.want)
			if tt.want != nil {
				assert.Len(t, envs.All, len(tt.envs), "nothing may be stored")
			}
		})
	}
}

func TestCreateRejectsServiceConfig(t *testing.T) {
	const ok = "version: 1\nport: 80\n"
	tests := map[string]testutil.Files{
		"no file":             {},
		"empty":               {configPath: ""},
		"not yaml":            {configPath: "{"},
		"unknown field":       {configPath: ok + "prot: 1"},
		"version":             {configPath: "version: 2\nport: 80"},
		"port":                {configPath: "version: 1\nport: 70000"},
		"route":               {configPath: ok + "route: api"},
		"route injection":     {configPath: ok + "route: \"/x\\n- evil\""},
		"health injection":    {configPath: ok + "healthPath: \"/x, port: 1 }\""},
		"env name":            {configPath: ok + "env: {\"A B\": x}"},
		"reserved env":        {configPath: ok + "env: {MONGO_URL: x}"},
		"unknown placeholder": {configPath: ok + "env: {A: \"${NOPE}\"}"},
		"seed missing":        {configPath: ok + "postgres: {seed: [a.sql]}"},
		"seed type":           {configPath: ok + "postgres: {seed: [a.js]}", "a.js": ""},
		"seed twice":          {configPath: ok + "postgres: {seed: [x/a.sql, y/a.sql]}", "x/a.sql": "", "y/a.sql": ""},
		"seed binary":         {configPath: ok + "postgres: {seed: [a.sql]}", "a.sql": "\xff"},
		"seeds too large": {
			configPath: ok + "postgres: {seed: [a.sql]}\nmongo: {seed: [a.js]}",
			"a.sql":    strings.Repeat("x", 200<<10), "a.js": strings.Repeat("x", 100<<10),
		},
	}
	for name, files := range tests {
		t.Run(name, func(t *testing.T) {
			svc := newService(&testutil.Environments{}, testutil.Sources{"orders.git@main": files})
			_, err := svc.Create(context.Background(), alice, request("orders"))
			require.ErrorIs(t, err, domain.ErrInvalidServiceConfig)
		})
	}
}

func TestList(t *testing.T) {
	svc := newService(&testutil.Environments{All: []*domain.Environment{{Name: "a", Owner: "alice"}, {Name: "b", Owner: "bob"}}}, nil)
	for owner, want := range map[string]int{"": 2, "alice": 1, "nobody": 0} {
		got, err := svc.List(context.Background(), owner)
		require.NoError(t, err)
		assert.Len(t, got, want, owner)
	}
}

func TestDelete(t *testing.T) {
	tests := []struct {
		name string
		user domain.User
		env  string
		want error
	}{
		{"owner", domain.User{Username: "alice", Role: domain.RoleUser}, "demo", nil},
		{"admin", domain.User{Username: "root", Role: domain.RoleAdmin}, "demo", nil},
		{"someone else", domain.User{Username: "bob", Role: domain.RoleUser}, "demo", domain.ErrForbidden},
		{"missing", domain.User{Username: "alice", Role: domain.RoleUser}, "other", domain.ErrEnvironmentNotFound},
		{"bad name", domain.User{Username: "alice", Role: domain.RoleUser}, "../x", domain.ErrInvalidInput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envs := &testutil.Environments{All: []*domain.Environment{{Name: "demo", Owner: "alice"}}}
			err := newService(envs, nil).Delete(context.Background(), &tt.user, tt.env)
			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, tt.want == nil, len(envs.All) == 0)
		})
	}
}
