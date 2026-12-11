package registry_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rulyotano/testing-envs/internal/infrastructure/registry"
)

func TestExists(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		switch r.URL.Path {
		case "/v2/team/orders/manifests/abc":
			w.WriteHeader(http.StatusOK)
		case "/v2/team/orders/manifests/locked":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	reg := registry.New(registry.Options{URL: srv.URL + "/", Username: "u", Password: "p"})
	ctx := context.Background()

	ok, err := reg.Exists(ctx, "localhost:5001/team/orders", "abc")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, http.MethodHead, got.Method)
	assert.Contains(t, got.Header.Get("Accept"), "application/vnd.oci.image.index.v1+json")
	user, pass, _ := got.BasicAuth()
	assert.Equal(t, []string{"u", "p"}, []string{user, pass})

	ok, err = reg.Exists(ctx, "localhost:5001/team/orders", "missing")
	require.NoError(t, err)
	assert.False(t, ok)

	_, err = reg.Exists(ctx, "localhost:5001/team/orders", "locked")
	assert.ErrorContains(t, err, "401")

	_, err = reg.Exists(ctx, "localhost:5001/team/orders", "../x")
	assert.Error(t, err)
}

func TestRegistryFromImageName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _, hasAuth := r.BasicAuth()
		if r.URL.Path == "/v2/orders/manifests/abc" && !hasAuth {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	// Without URL, the host comes from the image, over plain HTTP for loopback addresses.
	// Credentials are not sent there.
	reg := registry.New(registry.Options{Username: "u", Password: "p"})
	ok, err := reg.Exists(context.Background(), srv.Listener.Addr().String()+"/orders", "abc")
	require.NoError(t, err)
	assert.True(t, ok)
}

func TestUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	_, err := registry.New(registry.Options{URL: srv.URL}).Exists(context.Background(), "x/orders", "abc")
	assert.Error(t, err)
}
