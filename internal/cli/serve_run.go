package cli

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mattn/go-isatty"

	"punnet/internal/auth"
	appconfig "punnet/internal/config"
	"punnet/internal/httpapi"
)

func runServe(cliCfg config, version string) error {
	opts := cliCfg.opts
	opts.Runtime = true
	cfg, err := appconfig.Load(opts)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if cfg.Auth.Enabled {
		users, err := auth.LoadUsers(cfg.Home)
		if err != nil {
			return err
		}
		if len(users.Users) == 0 {
			if stdinIsTerminal() {
				if err := setupFirstAdmin(cfg.Home); err != nil {
					return err
				}
				return nil
			}
			logger.Warn("no admin user yet; create one with punnet user add")
		}
		if cfg.Auth.SigningKey == "" {
			key, err := auth.LoadOrCreateSigningKey(cfg.Home)
			if err != nil {
				return err
			}
			cfg.Auth.SigningKey = key
		}
	}
	srv, err := httpapi.New(cfg, version, logger)
	if err != nil {
		return err
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Start() }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case <-sig:
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(ctx)
	}
}

func stdinIsTerminal() bool {
	return isatty.IsTerminal(os.Stdin.Fd())
}

func setupFirstAdmin(home string) error {
	if !stdinIsTerminal() {
		return fmt.Errorf("no admin user yet; start punnet serve from a terminal to create one")
	}
	in := bufio.NewReader(os.Stdin)
	fmt.Fprint(os.Stderr, "Create first admin username [admin]: ")
	name, _ := in.ReadString('\n')
	name = strings.TrimSpace(name)
	if name == "" {
		name = "admin"
	}
	fmt.Fprint(os.Stderr, "Password: ")
	pass, _ := in.ReadString('\n')
	pass = strings.TrimSpace(pass)
	if pass == "" {
		return fmt.Errorf("password is required")
	}
	hash, err := auth.HashPassword(pass)
	if err != nil {
		return err
	}
	users := &auth.File{}
	users.Upsert(auth.User{Username: name, PasswordHash: hash, Role: auth.RoleAdmin})
	if err := users.Save(home); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "created admin %s; start punnet serve again\n", name)
	return nil
}
