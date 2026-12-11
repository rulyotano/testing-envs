package application

import (
	"context"
	"log/slog"
	"sync"
)

// Status is the state of an environment or of one of its services. It is calculated on every
// read from the cluster and the image registry, and never stored.
type Status string

// The statuses, in the order the rules check them.
const (
	StatusUnknown         Status = "Unknown"         // the cluster cannot be reached
	StatusDeleting        Status = "Deleting"        // removed from Git, still in the cluster
	StatusPending         Status = "Pending"         // in Git, not in the cluster yet
	StatusFailed          Status = "Failed"          // deployed, but broken
	StatusReady           Status = "Ready"           // running the expected commits
	StatusWaitingForImage Status = "WaitingForImage" // CI has not pushed an image yet, or failed
	StatusDeploying       Status = "Deploying"       // anything else
)

// StatusReader reads what runs in the cluster. It never changes anything.
type StatusReader interface {
	// Get returns nil, and no error, if nothing of the environment is in the cluster.
	Get(ctx context.Context, name string) (*Observed, error)
	List(ctx context.Context) ([]*Observed, error)
}

// ImageRegistry finds images.
type ImageRegistry interface {
	Exists(ctx context.Context, image, tag string) (bool, error)
}

// Observed is what the cluster shows for one environment.
type Observed struct {
	Name  string
	Owner string
	// Application is false when only the namespace is left, while it is being deleted.
	Application bool
	Sync        string   // Argo CD sync status, such as Synced
	Health      string   // Argo CD health status, such as Healthy or Degraded
	Operation   string   // phase of Argo CD's last operation, such as Failed
	Images      []string // every image the Application runs, as image:tag
	// Deployments of the services, by service name.
	Deployments map[string]Deployment
}

// Deployment is the observed state of one service.
type Deployment struct {
	Image  string // image:tag of its main container
	Ready  bool   // rolled out, and every replica available
	Reason string // why a pod of the current version is not running, such as ImagePullBackOff
}

// StatusInput is what EnvironmentStatus decides from.
type StatusInput struct {
	HasFile       bool // the environment is in the GitOps repository
	ClusterDown   bool
	Observed      *Observed // nil if nothing is in the cluster
	Expected      []string  // image:tag of every service
	ImagesMissing bool      // at least one expected image is not in the registry
}

// EnvironmentStatus applies the status rules in ARCHITECTURE.md §6. The first match wins.
func EnvironmentStatus(in StatusInput) Status {
	obs := in.Observed
	switch {
	case in.ClusterDown:
		return StatusUnknown
	case !in.HasFile:
		return StatusDeleting
	case obs == nil || !obs.Application:
		return StatusPending
	case (obs.Health == "Degraded" || obs.Operation == "Failed" || obs.Operation == "Error") && !in.ImagesMissing:
		return StatusFailed
	case obs.Sync == "Synced" && obs.Health == "Healthy" && containsAll(obs.Images, in.Expected):
		return StatusReady
	case in.ImagesMissing:
		return StatusWaitingForImage
	default:
		return StatusDeploying
	}
}

// ServiceInput is what ServiceStatus decides from.
type ServiceInput struct {
	ClusterDown  bool
	Expected     string // image:tag
	ImageMissing bool
	Deployment   *Deployment // nil if not in the cluster
}

// Pod waiting reasons that do not go away by waiting.
var failing = map[string]bool{
	"ImagePullBackOff": true, "ErrImagePull": true, "InvalidImageName": true,
	"CrashLoopBackOff": true, "CreateContainerConfigError": true, "CreateContainerError": true,
	"RunContainerError": true, "Unschedulable": true,
}

// ServiceStatus returns the status of one service, and a message that explains it.
func ServiceStatus(in ServiceInput) (Status, string) {
	d := in.Deployment
	switch {
	case in.ClusterDown:
		return StatusUnknown, ""
	case in.ImageMissing:
		return StatusWaitingForImage, "the image is not in the registry yet"
	case d == nil:
		return StatusPending, ""
	case d.Image != in.Expected:
		return StatusDeploying, "an older version is still running"
	case failing[d.Reason]:
		return StatusFailed, d.Reason
	case d.Ready:
		return StatusReady, ""
	default:
		return StatusDeploying, d.Reason
	}
}

func containsAll(have, want []string) bool {
	set := make(map[string]bool, len(have))
	for _, h := range have {
		set[h] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}

// imageCache remembers images that exist. Tags are commit SHAs, so they never change.
type imageCache struct {
	registry ImageRegistry
	mu       sync.Mutex
	known    map[string]bool
}

// imageCheck checks images for one request. Once the registry fails, it assumes that every
// image exists, so a registry that is down makes a request neither slow nor fail.
type imageCheck struct {
	cache *imageCache
	down  bool
}

func (c *imageCache) check() *imageCheck { return &imageCheck{cache: c} }

func (c *imageCheck) exists(ctx context.Context, image, tag string) bool {
	if c.down {
		return true
	}
	key := image + ":" + tag
	c.cache.mu.Lock()
	known := c.cache.known[key]
	c.cache.mu.Unlock()
	if known {
		return true
	}
	ok, err := c.cache.registry.Exists(ctx, image, tag)
	if err != nil {
		slog.Warn("checking image; assuming it exists", "image", key, "error", err)
		c.down = true
		return true
	}
	if ok {
		c.cache.mu.Lock()
		c.cache.known[key] = true
		c.cache.mu.Unlock()
	}
	return ok
}
