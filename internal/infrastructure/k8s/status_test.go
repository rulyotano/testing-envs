package k8s_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/infrastructure/k8s"
)

var ctx = context.Background()

func labels(env string, extra ...string) map[string]string {
	l := map[string]string{"app": "testing-envs", "env": env, "owner": "alice"}
	for i := 0; i+1 < len(extra); i += 2 {
		l[extra[i]] = extra[i+1]
	}
	return l
}

func app(name string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "argoproj.io/v1alpha1",
		"kind":       "Application",
		"metadata": map[string]any{
			"name": "env-" + name, "namespace": "argocd",
			"labels": map[string]any{"app": "testing-envs", "owner": "alice"},
		},
		"status": map[string]any{
			"sync":           map[string]any{"status": "Synced"},
			"health":         map[string]any{"status": "Healthy"},
			"operationState": map[string]any{"phase": "Succeeded"},
			"summary":        map[string]any{"images": []any{"reg/orders:abc", "mongo:8"}},
		},
	}}
}

func namespace(name string) *corev1.Namespace {
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "env-" + name, Labels: labels(name)}}
}

func deployment(env, name, service, image string, available int32) *appsv1.Deployment {
	one := int32(1)
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "env-" + env, Generation: 2,
			Labels: labels(env, "component", name, "service", service),
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &one,
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "main", Image: image}}}},
		},
		Status: appsv1.DeploymentStatus{
			ObservedGeneration: 2, Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: available,
		},
	}
}

func pod(env, component, image, waiting string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: component + "-" + image, Namespace: "env-" + env, Labels: labels(env, "component", component)},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "main", Image: image}}},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{
			Name: "main", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: waiting}},
		}}},
	}
}

func newReader(dynamicObjects []runtime.Object, objects ...runtime.Object) *k8s.StatusReader {
	gvr := schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "applications"}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{gvr: "ApplicationList"}, dynamicObjects...)
	return k8s.NewWithClients(dyn, fake.NewClientset(objects...), "argocd")
}

func TestReader(t *testing.T) {
	reader := newReader([]runtime.Object{app("demo")},
		namespace("demo"),
		deployment("demo", "orders", "orders", "reg/orders:abc", 0),
		deployment("demo", "orders-postgres", "orders", "postgres:17", 1), // a database, not a service
		deployment("demo", "users", "users", "reg/users:def", 1),
		pod("demo", "orders", "reg/orders:abc", "CrashLoopBackOff"),
		pod("demo", "users", "reg/users:old", "ImagePullBackOff"), // an old version; does not count
		namespace("gone"), // being deleted: the Application is already gone
		deployment("other", "x", "x", "x", 1),
	)
	want := &application.Observed{
		Name: "demo", Owner: "alice", Application: true,
		Sync: "Synced", Health: "Healthy", Operation: "Succeeded",
		Images: []string{"reg/orders:abc", "mongo:8"},
		Deployments: map[string]application.Deployment{
			"orders": {Image: "reg/orders:abc", Reason: "CrashLoopBackOff"},
			"users":  {Image: "reg/users:def", Ready: true},
		},
	}

	got, err := reader.Get(ctx, "demo")
	require.NoError(t, err)
	assert.Equal(t, want, got)

	got, err = reader.Get(ctx, "gone")
	require.NoError(t, err)
	assert.Equal(t, &application.Observed{Name: "gone", Owner: "alice", Deployments: map[string]application.Deployment{}}, got)

	got, err = reader.Get(ctx, "nothing")
	require.NoError(t, err)
	assert.Nil(t, got)

	list, err := reader.List(ctx)
	require.NoError(t, err)
	byName := map[string]*application.Observed{}
	for _, obs := range list {
		byName[obs.Name] = obs
	}
	assert.Equal(t, want, byName["demo"])
	assert.Contains(t, byName, "gone")
	assert.Len(t, list, 3) // demo, gone, and other's orphan Deployment
}
