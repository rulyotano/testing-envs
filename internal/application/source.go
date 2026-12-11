// Package application holds the use cases.
package application

import "context"

// SourceControl reads service repositories, on any Git server.
type SourceControl interface {
	// Checkout reads the tip of a branch. It returns domain.ErrBranchNotFound if there is none.
	Checkout(ctx context.Context, repoURL, branch string) (Source, error)
	// Branches lists the branches of a repository.
	Branches(ctx context.Context, repoURL string) ([]string, error)
}

// Source is a repository at one commit.
type Source interface {
	Commit() string
	// ReadFile returns domain.ErrFileNotFound if there is no such file, and fails if it is
	// larger than maxBytes.
	ReadFile(path string, maxBytes int64) ([]byte, error)
}
