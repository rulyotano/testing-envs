package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sync"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-billy/v5/util"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/rulyotano/testing-envs/internal/domain"
)

const (
	branch       = "main"
	readMaxAge   = 10 * time.Second
	pushAttempts = 3
)

// Store reads and changes files in the GitOps repository, using a clone held in memory.
type Store struct {
	url  string
	auth transport.AuthMethod

	mu       sync.Mutex
	repo     *gogit.Repository // nil until the first use
	pulledAt time.Time
}

// NewStore returns a Store. It connects on first use.
func NewStore(url string, creds Credentials) *Store {
	return &Store{url: url, auth: creds.For(url)}
}

// read runs fn on files that are at most readMaxAge old.
func (s *Store) read(ctx context.Context, fn func(billy.Filesystem) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	wt, err := s.refresh(ctx, readMaxAge)
	if err != nil {
		return err
	}
	return fn(wt.Filesystem)
}

// change is one file to write, or to remove if content is nil.
type change struct {
	path    string
	content []byte
}

// write commits and pushes the change that fn returns. If someone else pushes first, it starts
// again, so fn can run several times and must check its conditions each time.
func (s *Store) write(ctx context.Context, message, actor string, fn func(billy.Filesystem) (change, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for attempt := range pushAttempts {
		wt, err := s.refresh(ctx, 0)
		if err != nil {
			return err
		}
		c, err := fn(wt.Filesystem)
		if err != nil {
			return err
		}
		if err := commit(wt, c, message, actor); err != nil {
			return err
		}
		err = s.push(ctx)
		if err == nil {
			s.pulledAt = time.Now()
			return nil
		}
		if errors.Is(err, domain.ErrGitUnavailable) {
			s.pulledAt = time.Time{} // drop the local commit on next use
			return err
		}
		slog.Warn("push rejected", "attempt", attempt, "error", err)
	}
	s.pulledAt = time.Time{}
	return domain.ErrConflict
}

func commit(wt *gogit.Worktree, c change, message, actor string) error {
	if c.content == nil {
		if _, err := wt.Remove(c.path); err != nil {
			return fmt.Errorf("removing %s: %w", c.path, err)
		}
	} else {
		if err := util.WriteFile(wt.Filesystem, c.path, c.content, 0o644); err != nil {
			return fmt.Errorf("writing %s: %w", c.path, err)
		}
		if _, err := wt.Add(c.path); err != nil {
			return fmt.Errorf("staging %s: %w", c.path, err)
		}
	}
	_, err := wt.Commit(message, &gogit.CommitOptions{Author: &object.Signature{
		Name: actor, Email: actor + "@testing-envs.invalid", When: time.Now(),
	}})
	if err != nil {
		return fmt.Errorf("committing %s: %w", c.path, err)
	}
	return nil
}

func (s *Store) push(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	err := s.repo.PushContext(ctx, &gogit.PushOptions{
		Auth:     s.auth,
		RefSpecs: []config.RefSpec{"refs/heads/" + branch + ":refs/heads/" + branch},
	})
	// Servers word a rejected push differently, so treat every other error as one; refreshing
	// before the next attempt tells the difference.
	if err != nil && (ctx.Err() != nil ||
		errors.Is(err, transport.ErrAuthenticationRequired) ||
		errors.Is(err, transport.ErrAuthorizationFailed)) {
		return fmt.Errorf("%w: pushing: %v", domain.ErrGitUnavailable, err)
	}
	return err
}

// refresh makes the clone match the remote, unless it did so less than maxAge ago.
func (s *Store) refresh(ctx context.Context, maxAge time.Duration) (*gogit.Worktree, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if s.repo == nil {
		repo, err := gogit.CloneContext(ctx, memory.NewStorage(), memfs.New(), &gogit.CloneOptions{
			URL:           s.url,
			Auth:          s.auth,
			ReferenceName: plumbing.NewBranchReferenceName(branch),
			SingleBranch:  true,
			Tags:          gogit.NoTags,
		})
		if err != nil {
			return nil, fmt.Errorf("%w: cloning GitOps repository: %v", domain.ErrGitUnavailable, err)
		}
		s.repo, s.pulledAt = repo, time.Now()
	}
	wt, err := s.repo.Worktree()
	if err != nil {
		return nil, fmt.Errorf("opening worktree: %w", err)
	}
	if time.Since(s.pulledAt) < maxAge {
		return wt, nil
	}
	err = s.repo.FetchContext(ctx, &gogit.FetchOptions{Auth: s.auth, Tags: gogit.NoTags, Force: true})
	if err != nil && !errors.Is(err, gogit.NoErrAlreadyUpToDate) {
		return nil, fmt.Errorf("%w: fetching GitOps repository: %v", domain.ErrGitUnavailable, err)
	}
	ref, err := s.repo.Reference(plumbing.NewRemoteReferenceName("origin", branch), true)
	if err != nil {
		return nil, fmt.Errorf("finding %s: %w", branch, err)
	}
	if err := wt.Reset(&gogit.ResetOptions{Commit: ref.Hash(), Mode: gogit.HardReset}); err != nil {
		return nil, fmt.Errorf("resetting to %s: %w", branch, err)
	}
	s.pulledAt = time.Now()
	return wt, nil
}

// readFile returns notFound if the file does not exist.
func readFile(files billy.Filesystem, path string, notFound error) ([]byte, error) {
	data, err := util.ReadFile(files, path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, notFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return data, nil
}
