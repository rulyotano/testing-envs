package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/domain"
)

// SourceControl implements application.SourceControl.
type SourceControl struct {
	creds    Credentials
	rewrites []Rewrite
}

// Rewrite replaces the start of repository URLs, like git's url.<base>.insteadOf. It is for
// when the API reaches the Git server under another name than the one in the catalog, such as
// http://gitea:3000/ for http://localhost:3000/ inside a container.
type Rewrite struct{ From, To string }

// NewSourceControl returns a SourceControl. The first matching rewrite applies.
func NewSourceControl(creds Credentials, rewrites ...Rewrite) *SourceControl {
	return &SourceControl{creds: creds, rewrites: rewrites}
}

func (s *SourceControl) rewrite(repoURL string) string {
	for _, r := range s.rewrites {
		if rest, ok := strings.CutPrefix(repoURL, r.From); ok {
			return r.To + rest
		}
	}
	return repoURL
}

// Checkout implements application.SourceControl.
func (s *SourceControl) Checkout(ctx context.Context, repoURL, branch string) (application.Source, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	repoURL = s.rewrite(repoURL)

	ref := plumbing.NewBranchReferenceName(branch)
	refs, err := s.list(ctx, repoURL)
	if err != nil {
		return nil, err
	}
	found := false
	for _, r := range refs {
		found = found || r.Name() == ref
	}
	if !found {
		return nil, fmt.Errorf("%w: %s", domain.ErrBranchNotFound, branch)
	}

	repo, err := gogit.CloneContext(ctx, memory.NewStorage(), nil, &gogit.CloneOptions{
		URL:           repoURL,
		Auth:          s.creds.For(repoURL),
		ReferenceName: ref,
		SingleBranch:  true,
		Depth:         1,
		Tags:          gogit.NoTags,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: fetching %s: %v", domain.ErrGitUnavailable, branch, err)
	}
	head, err := repo.Head()
	if err != nil {
		return nil, fmt.Errorf("reading head of %s: %w", branch, err)
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return nil, fmt.Errorf("reading commit %s: %w", head.Hash(), err)
	}
	return &source{commit: commit}, nil
}

// Branches implements application.SourceControl.
func (s *SourceControl) Branches(ctx context.Context, repoURL string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	refs, err := s.list(ctx, s.rewrite(repoURL))
	if err != nil {
		return nil, err
	}
	branches := []string{}
	for _, r := range refs {
		if r.Name().IsBranch() {
			branches = append(branches, r.Name().Short())
		}
	}
	return branches, nil
}

// list is "git ls-remote".
func (s *SourceControl) list(ctx context.Context, repoURL string) ([]*plumbing.Reference, error) {
	remote := gogit.NewRemote(memory.NewStorage(), &config.RemoteConfig{Name: "origin", URLs: []string{repoURL}})
	refs, err := remote.ListContext(ctx, &gogit.ListOptions{Auth: s.creds.For(repoURL)})
	if err != nil {
		return nil, fmt.Errorf("%w: listing branches: %v", domain.ErrGitUnavailable, err)
	}
	return refs, nil
}

type source struct {
	commit *object.Commit
}

func (s *source) Commit() string { return s.commit.Hash.String() }

func (s *source) ReadFile(path string, maxBytes int64) ([]byte, error) {
	file, err := s.commit.File(path)
	if errors.Is(err, object.ErrFileNotFound) {
		return nil, fmt.Errorf("%w: %s", domain.ErrFileNotFound, path)
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if file.Size > maxBytes {
		return nil, fmt.Errorf("%w: %s is too large", domain.ErrInvalidServiceConfig, path)
	}
	r, err := file.Reader()
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	data, err := io.ReadAll(r)
	if closeErr := r.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return data, nil
}
