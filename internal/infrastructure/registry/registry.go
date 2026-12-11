// Package registry finds images in any registry that speaks the OCI distribution API.
package registry

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const timeout = 3 * time.Second

// Accepted manifest types: single and multi-platform, OCI and Docker.
var accept = strings.Join([]string{
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
	"application/vnd.docker.distribution.manifest.v2+json",
}, ", ")

var tagPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// Options configures a Registry.
type Options struct {
	// URL, if set, receives every request, whatever registry the image names; for example
	// http://registry:5000 when the API runs in a container. Otherwise the registry is the
	// first part of the image name.
	URL string
	// Username and Password are sent only to URL, and only if it is set.
	Username, Password string
	Client             *http.Client // optional
}

// Registry implements application.ImageRegistry.
type Registry struct {
	opts Options
}

// New returns a Registry.
func New(opts Options) *Registry {
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: timeout}
	}
	opts.URL = strings.TrimSuffix(opts.URL, "/")
	return &Registry{opts: opts}
}

// Exists reports whether image:tag is in its registry. Any answer but "found" or "not found",
// such as a registry that wants a login, is an error.
func (r *Registry) Exists(ctx context.Context, image, tag string) (bool, error) {
	if !tagPattern.MatchString(tag) {
		return false, fmt.Errorf("invalid tag %q", tag)
	}
	base, repo := r.split(image)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, base+"/v2/"+repo+"/manifests/"+tag, nil)
	if err != nil {
		return false, fmt.Errorf("checking %s:%s: %w", image, tag, err)
	}
	req.Header.Set("Accept", accept)
	if r.opts.URL != "" && r.opts.Username != "" {
		req.SetBasicAuth(r.opts.Username, r.opts.Password)
	}
	resp, err := r.opts.Client.Do(req)
	if err != nil {
		return false, fmt.Errorf("checking %s:%s: %w", image, tag, err)
	}
	if err := resp.Body.Close(); err != nil {
		return false, fmt.Errorf("checking %s:%s: %w", image, tag, err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("checking %s:%s: registry answered %s", image, tag, resp.Status)
	}
}

// split returns the base URL of the registry and the repository within it.
func (r *Registry) split(image string) (base, repo string) {
	host, rest, found := strings.Cut(image, "/")
	// Like Docker: the first part is a registry only if it looks like a host name.
	if !found || (!strings.ContainsAny(host, ".:") && host != "localhost") {
		host, rest = "registry-1.docker.io", image
		if !strings.Contains(rest, "/") {
			rest = "library/" + rest
		}
	}
	if r.opts.URL != "" {
		return r.opts.URL, rest
	}
	scheme := "https"
	if hostname := strings.Trim(stripPort(host), "[]"); hostname == "localhost" || net.ParseIP(hostname).IsLoopback() {
		scheme = "http" // local registries rarely have TLS
	}
	return scheme + "://" + host, rest
}

func stripPort(host string) string {
	u := url.URL{Host: host}
	return u.Hostname()
}
