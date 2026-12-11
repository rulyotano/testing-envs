// Command api serves the testing environments API.
//
// "api hash" reads a password from standard input and prints its hash, for the users file.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/infrastructure/config"
	"github.com/rulyotano/testing-envs/internal/infrastructure/git"
	"github.com/rulyotano/testing-envs/internal/infrastructure/userfile"
	"github.com/rulyotano/testing-envs/internal/presentation"
)

func main() {
	run := serve
	if len(os.Args) == 2 && os.Args[1] == "hash" {
		run = hashPassword
	}
	if err := run(); err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func hashPassword() error {
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() || in.Text() == "" {
		return errors.New("no password on standard input")
	}
	hash, err := bcrypt.GenerateFromPassword(in.Bytes(), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hashing password: %w", err)
	}
	fmt.Println(string(hash))
	return nil
}

func serve() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	users, err := userfile.Load(cfg.UsersFile)
	if err != nil {
		return err
	}
	auth, err := application.NewAuthService(users, []byte(cfg.JWTSecret))
	if err != nil {
		return err
	}
	creds := git.Credentials{BaseURL: cfg.GitOpsRepo, Username: cfg.GitUsername, Token: cfg.GitToken}
	store := git.NewStore(cfg.GitOpsRepo, creds)
	envs := application.NewEnvironmentService(
		git.NewEnvironmentRepository(store), git.NewServiceRepository(store), git.NewSourceControl(creds),
		application.EnvironmentOptions{
			BaseDomain: cfg.BaseDomain,
			BasePort:   cfg.BasePort,
			MaxPerUser: 3,
			TTL:        7 * 24 * time.Hour,
		})
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           presentation.NewRouter(envs, auth),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("listening", "address", cfg.ListenAddr)
	select {
	case err := <-failed:
		return fmt.Errorf("serving: %w", err)
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		return fmt.Errorf("shutting down: %w", err)
	}
	return nil
}
