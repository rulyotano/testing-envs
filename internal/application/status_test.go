package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/domain"
	"github.com/rulyotano/testing-envs/internal/testutil"
)

const (
	newImage = "reg/orders:new"
	oldImage = "reg/orders:old"
)

func TestEnvironmentStatus(t *testing.T) {
	healthy := func(images ...string) *application.Observed {
		return &application.Observed{Application: true, Sync: "Synced", Health: "Healthy", Images: images}
	}
	tests := []struct {
		name string
		in   application.StatusInput
		want application.Status
	}{
		{"cluster down", application.StatusInput{HasFile: true, ClusterDown: true}, application.StatusUnknown},
		{"no file, Application left", application.StatusInput{Observed: healthy()}, application.StatusDeleting},
		{"no Application yet", application.StatusInput{HasFile: true}, application.StatusPending},
		{"only the old namespace", application.StatusInput{HasFile: true, Observed: &application.Observed{}}, application.StatusPending},
		{"degraded", application.StatusInput{HasFile: true, Observed: &application.Observed{Application: true, Health: "Degraded"}}, application.StatusFailed},
		{"sync failed", application.StatusInput{HasFile: true, Observed: &application.Observed{Application: true, Operation: "Failed"}}, application.StatusFailed},
		{"sync error", application.StatusInput{HasFile: true, Observed: &application.Observed{Application: true, Operation: "Error"}}, application.StatusFailed},
		{"ready", application.StatusInput{HasFile: true, Observed: healthy(newImage, "mongo:8"), Expected: []string{newImage}}, application.StatusReady},
		{"healthy but old image", application.StatusInput{HasFile: true, Observed: healthy(oldImage), Expected: []string{newImage}}, application.StatusDeploying},
		{"waiting for image", application.StatusInput{HasFile: true, Observed: healthy(oldImage), Expected: []string{newImage}, ImagesMissing: true}, application.StatusWaitingForImage},
		{"degraded while waiting for image", application.StatusInput{HasFile: true, Observed: &application.Observed{Application: true, Health: "Degraded"}, ImagesMissing: true}, application.StatusWaitingForImage},
		{"progressing", application.StatusInput{HasFile: true, Observed: &application.Observed{Application: true, Sync: "Synced", Health: "Progressing"}}, application.StatusDeploying},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, application.EnvironmentStatus(tt.in))
		})
	}
}

func TestServiceStatus(t *testing.T) {
	tests := []struct {
		name        string
		in          application.ServiceInput
		want        application.Status
		wantMessage string
	}{
		{"cluster down", application.ServiceInput{ClusterDown: true, ImageMissing: true}, application.StatusUnknown, ""},
		{"no image", application.ServiceInput{Expected: newImage, ImageMissing: true}, application.StatusWaitingForImage, "the image is not in the registry yet"},
		{"no Deployment", application.ServiceInput{Expected: newImage}, application.StatusPending, ""},
		{"old version", application.ServiceInput{Expected: newImage, Deployment: &application.Deployment{Image: oldImage, Ready: true}}, application.StatusDeploying, "an older version is still running"},
		{"crashing", application.ServiceInput{Expected: newImage, Deployment: &application.Deployment{Image: newImage, Reason: "CrashLoopBackOff"}}, application.StatusFailed, "CrashLoopBackOff"},
		{"ready", application.ServiceInput{Expected: newImage, Deployment: &application.Deployment{Image: newImage, Ready: true}}, application.StatusReady, ""},
		{"starting", application.ServiceInput{Expected: newImage, Deployment: &application.Deployment{Image: newImage, Reason: "ContainerCreating"}}, application.StatusDeploying, "ContainerCreating"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, msg := application.ServiceStatus(tt.in)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantMessage, msg)
		})
	}
}

func deployed(name, commit string) *domain.Environment {
	return &domain.Environment{
		Name: name, Owner: "alice", Host: name + ".example.test", CreatedAt: now, ExpiresAt: now,
		Services: []domain.EnvironmentService{{Name: "orders", Commit: commit, Image: "reg/orders"}},
	}
}

func TestGetStatus(t *testing.T) {
	envs := &testutil.Environments{All: []*domain.Environment{deployed("demo", "new")}}
	cluster := &testutil.Cluster{Observed: map[string]*application.Observed{"demo": {
		Name: "demo", Application: true, Sync: "Synced", Health: "Healthy", Images: []string{newImage},
		Deployments: map[string]application.Deployment{"orders": {Image: newImage, Ready: true}},
	}}}
	registry := &testutil.Registry{}
	svc := newServiceWith(envs, nil, cluster, registry)
	ctx := context.Background()

	got, err := svc.Get(ctx, "demo")
	require.NoError(t, err)
	assert.Equal(t, application.StatusReady, got.Status)
	assert.Equal(t, application.StatusReady, got.Services[0].Status)

	// An image that exists is never checked again.
	_, err = svc.Get(ctx, "demo")
	require.NoError(t, err)
	assert.Equal(t, 1, registry.Calls)

	cluster.Err = errors.New("connection refused")
	got, err = svc.Get(ctx, "demo")
	require.NoError(t, err, "a cluster that is down must not fail the request")
	assert.Equal(t, application.StatusUnknown, got.Status)
	assert.Equal(t, application.StatusUnknown, got.Services[0].Status)
}

func TestImagesMissing(t *testing.T) {
	envs := &testutil.Environments{All: []*domain.Environment{deployed("demo", "new")}}
	registry := &testutil.Registry{Missing: map[string]bool{newImage: true}}
	cluster := &testutil.Cluster{Observed: map[string]*application.Observed{"demo": {Name: "demo", Application: true, Health: "Degraded"}}}
	svc := newServiceWith(envs, nil, cluster, registry)
	got, err := svc.Get(context.Background(), "demo")
	require.NoError(t, err)
	assert.Equal(t, application.StatusWaitingForImage, got.Status)
	assert.Equal(t, application.StatusWaitingForImage, got.Services[0].Status)

	// A registry that cannot answer counts as "the image exists".
	registry.Err = errors.New("timeout")
	got, err = svc.Get(context.Background(), "demo")
	require.NoError(t, err)
	assert.Equal(t, application.StatusFailed, got.Status)
}

func TestListIncludesDeleting(t *testing.T) {
	envs := &testutil.Environments{All: []*domain.Environment{deployed("live", "new")}}
	cluster := &testutil.Cluster{Observed: map[string]*application.Observed{
		"live": {Name: "live", Owner: "alice", Application: true},
		"gone": {Name: "gone", Owner: "bob"},
	}}
	svc := newServiceWith(envs, nil, cluster, &testutil.Registry{})
	ctx := context.Background()

	all, err := svc.List(ctx, "")
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Equal(t, "gone", all[0].Name, "sorted by name")
	assert.Equal(t, application.StatusDeleting, all[0].Status)
	assert.Equal(t, "bob", all[0].Owner)
	assert.Equal(t, application.StatusDeploying, all[1].Status)

	mine, err := svc.List(ctx, "alice")
	require.NoError(t, err)
	assert.Len(t, mine, 1)

	got, err := svc.Get(ctx, "gone")
	require.NoError(t, err)
	assert.Equal(t, application.StatusDeleting, got.Status)

	cluster.Err = errors.New("down")
	all, err = svc.List(ctx, "")
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.Equal(t, application.StatusUnknown, all[0].Status)
	_, err = svc.Get(ctx, "gone")
	require.ErrorIs(t, err, domain.ErrEnvironmentNotFound)
}

func TestCreateWhileDeleting(t *testing.T) {
	cluster := &testutil.Cluster{Observed: map[string]*application.Observed{"demo": {Name: "demo"}}}
	envs := &testutil.Environments{}
	svc := newServiceWith(envs, one("version: 1\nport: 80\n"), cluster, &testutil.Registry{})
	_, err := svc.Create(context.Background(), alice, request("orders"))
	require.ErrorIs(t, err, domain.ErrEnvironmentDeleting)
	assert.Empty(t, envs.All)

	// If the cluster cannot be checked, creating still works.
	cluster.Err = errors.New("down")
	_, err = svc.Create(context.Background(), alice, request("orders"))
	require.NoError(t, err)
}
