// Package git implements storage and source access over the Git protocol, so it works with any
// Git server.
package git

import (
	"net/url"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
)

const timeout = 30 * time.Second

// Credentials are sent only to the server they belong to.
type Credentials struct {
	BaseURL  string // any URL on that server
	Username string
	Token    string
}

// For returns the credentials to use for a repository, or nil.
func (c Credentials) For(repoURL string) transport.AuthMethod {
	base, err1 := url.Parse(c.BaseURL)
	repo, err2 := url.Parse(repoURL)
	if err1 != nil || err2 != nil || c.Token == "" || base.Host == "" ||
		base.Scheme != repo.Scheme || base.Host != repo.Host {
		return nil
	}
	return &http.BasicAuth{Username: c.Username, Password: c.Token}
}
