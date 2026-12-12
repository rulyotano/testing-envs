// Package k8s reads the state of environments from the cluster. It only reads: the cluster is
// changed by Argo CD, from Git.
package k8s

import (
	"context"
	"fmt"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/rulyotano/testing-envs/internal/application"
)

const (
	timeout   = 5 * time.Second
	prefix    = "env-" // of namespaces and Applications
	selector  = "app=testing-envs"
	container = "main"
)

var applications = schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "applications"}

// StatusReader implements application.StatusReader. It needs get and list on Argo CD
// Applications, namespaces, Deployments and pods.
type StatusReader struct {
	dynamic   dynamic.Interface
	clientset kubernetes.Interface
	argoCD    string // namespace of the Applications
}

// New connects using a kubeconfig, found the standard way (KUBECONFIG, then ~/.kube/config).
// An empty context means the kubeconfig's current one. A server, if set, replaces the
// kubeconfig's address, for when the API reaches the cluster under another name; the
// cluster's certificate must be valid for that name too.
func New(kubeContext, server, argoCDNamespace string) (*StatusReader, error) {
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{CurrentContext: kubeContext, ClusterInfo: clientcmdapi.Cluster{Server: server}},
	).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("loading kubeconfig: %w", err)
	}
	cfg.Timeout = timeout
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("creating Kubernetes client: %w", err)
	}
	clientset, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("creating Kubernetes client: %w", err)
	}
	return NewWithClients(dyn, clientset, argoCDNamespace), nil
}

// NewWithClients returns a StatusReader that uses the given clients, such as fakes.
func NewWithClients(dyn dynamic.Interface, clientset kubernetes.Interface, argoCDNamespace string) *StatusReader {
	return &StatusReader{dynamic: dyn, clientset: clientset, argoCD: argoCDNamespace}
}

// List implements application.StatusReader.
func (s *StatusReader) List(ctx context.Context) ([]*application.Observed, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	labels := metav1.ListOptions{LabelSelector: selector}
	apps, err := s.dynamic.Resource(applications).Namespace(s.argoCD).List(ctx, labels)
	if err != nil {
		return nil, fmt.Errorf("listing Applications: %w", err)
	}
	namespaces, err := s.clientset.CoreV1().Namespaces().List(ctx, labels)
	if err != nil {
		return nil, fmt.Errorf("listing namespaces: %w", err)
	}
	deployments, err := s.clientset.AppsV1().Deployments("").List(ctx, labels)
	if err != nil {
		return nil, fmt.Errorf("listing Deployments: %w", err)
	}
	pods, err := s.clientset.CoreV1().Pods("").List(ctx, labels)
	if err != nil {
		return nil, fmt.Errorf("listing pods: %w", err)
	}
	b := builder{}
	for i := range apps.Items {
		b.application(&apps.Items[i])
	}
	for i := range namespaces.Items {
		b.namespace(&namespaces.Items[i])
	}
	b.workloads(deployments.Items, pods.Items)
	out := make([]*application.Observed, 0, len(b))
	for _, obs := range b {
		out = append(out, obs)
	}
	return out, nil
}

// Get implements application.StatusReader.
func (s *StatusReader) Get(ctx context.Context, name string) (*application.Observed, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	b := builder{}
	app, err := s.dynamic.Resource(applications).Namespace(s.argoCD).Get(ctx, prefix+name, metav1.GetOptions{})
	switch {
	case err == nil:
		b.application(app)
	case !apierrors.IsNotFound(err):
		return nil, fmt.Errorf("getting Application: %w", err)
	}
	ns, err := s.clientset.CoreV1().Namespaces().Get(ctx, prefix+name, metav1.GetOptions{})
	switch {
	case err == nil:
		b.namespace(ns)
	case apierrors.IsNotFound(err):
		return b[name], nil // nil if there is no Application either
	default:
		return nil, fmt.Errorf("getting namespace: %w", err)
	}
	labels := metav1.ListOptions{LabelSelector: selector}
	deployments, err := s.clientset.AppsV1().Deployments(prefix+name).List(ctx, labels)
	if err != nil {
		return nil, fmt.Errorf("listing Deployments: %w", err)
	}
	pods, err := s.clientset.CoreV1().Pods(prefix+name).List(ctx, labels)
	if err != nil {
		return nil, fmt.Errorf("listing pods: %w", err)
	}
	b.workloads(deployments.Items, pods.Items)
	return b[name], nil
}

// builder collects what belongs to each environment, by name.
type builder map[string]*application.Observed

func (b builder) get(name, owner string) *application.Observed {
	obs, ok := b[name]
	if !ok {
		obs = &application.Observed{Name: name, Deployments: map[string]application.Deployment{}}
		b[name] = obs
	}
	if obs.Owner == "" {
		obs.Owner = owner
	}
	return obs
}

func (b builder) application(app *unstructured.Unstructured) {
	name, ok := strings.CutPrefix(app.GetName(), prefix)
	if !ok {
		return
	}
	obs := b.get(name, app.GetLabels()["owner"])
	obs.Application = true
	obs.Sync, _, _ = unstructured.NestedString(app.Object, "status", "sync", "status")
	obs.Health, _, _ = unstructured.NestedString(app.Object, "status", "health", "status")
	obs.Operation, _, _ = unstructured.NestedString(app.Object, "status", "operationState", "phase")
	obs.Images, _, _ = unstructured.NestedStringSlice(app.Object, "status", "summary", "images")
}

func (b builder) namespace(ns *corev1.Namespace) {
	if name, ok := strings.CutPrefix(ns.Name, prefix); ok {
		b.get(name, ns.Labels["owner"])
	}
}

// workloads adds the Deployments of services, with the reason their pods are not running, if
// any. Only pods that run the Deployment's current image count.
func (b builder) workloads(deployments []appsv1.Deployment, pods []corev1.Pod) {
	reasons := map[string]string{} // by namespace/component/image
	for i := range pods {
		pod := &pods[i]
		if image, reason := podProblem(pod); reason != "" {
			reasons[pod.Namespace+"/"+pod.Labels["component"]+"/"+image] = reason
		}
	}
	for i := range deployments {
		d := &deployments[i]
		name, ok := strings.CutPrefix(d.Namespace, prefix)
		service := d.Labels["service"]
		// Databases are labeled with the service they belong to, but their component differs.
		if !ok || service == "" || d.Labels["component"] != service {
			continue
		}
		image := mainImage(d.Spec.Template.Spec.Containers)
		b.get(name, d.Labels["owner"]).Deployments[service] = application.Deployment{
			Image:  image,
			Ready:  rolledOut(d),
			Reason: reasons[d.Namespace+"/"+service+"/"+image],
		}
	}
}

func mainImage(containers []corev1.Container) string {
	for _, c := range containers {
		if c.Name == container {
			return c.Image
		}
	}
	return ""
}

func rolledOut(d *appsv1.Deployment) bool {
	want := int32(1)
	if d.Spec.Replicas != nil {
		want = *d.Spec.Replicas
	}
	st := d.Status
	return st.ObservedGeneration >= d.Generation && st.UpdatedReplicas == want &&
		st.AvailableReplicas == want && st.Replicas == want
}

// podProblem returns the image of a pod's main container and why it is not running, if it is not.
func podProblem(pod *corev1.Pod) (image, reason string) {
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason != "" {
			return mainImage(pod.Spec.Containers), c.Reason
		}
	}
	for _, c := range pod.Status.ContainerStatuses {
		if c.Name != container {
			continue
		}
		image = mainImage(pod.Spec.Containers)
		if c.State.Waiting != nil {
			return image, c.State.Waiting.Reason
		}
		if c.State.Terminated != nil {
			return image, c.State.Terminated.Reason
		}
	}
	return "", ""
}
