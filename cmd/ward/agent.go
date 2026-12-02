package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/Ward-Oss/ward/internal/config"
	"github.com/Ward-Oss/ward/internal/gitsrc"
	"github.com/Ward-Oss/ward/internal/nomadx"
	"github.com/Ward-Oss/ward/internal/reconcile"
	"github.com/Ward-Oss/ward/internal/server"
	"github.com/Ward-Oss/ward/internal/version"
)

func newAgentCmd() *cobra.Command {
	var (
		configPath string
		logLevel   string
		logFormat  string
	)
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Run the Ward agent",
		Long: `Run the Ward agent: it watches the Git repositories of the configured
applications, compares them with Nomad and syncs them. It also serves the
web UI and the HTTP API.`,
		Example: "  ward agent --config ward.hcl",
		RunE: func(cmd *cobra.Command, _ []string) error {
			log, err := newLogger(logLevel, logFormat)
			if err != nil {
				return err
			}
			cfg, err := config.LoadFile(configPath)
			if err != nil {
				return err
			}
			return runAgent(cmd.Context(), cfg, log)
		},
	}
	cmd.Flags().StringVarP(&configPath, "config", "c", envOr("WARD_CONFIG", "ward.hcl"), "configuration file (env WARD_CONFIG)")
	cmd.Flags().StringVar(&logLevel, "log-level", "info", "log level: debug, info, warn or error")
	cmd.Flags().StringVar(&logFormat, "log-format", "text", "log format: text or json")
	return cmd
}

func newValidateCmd() *cobra.Command {
	var configPath string
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Check a configuration file",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.LoadFile(configPath)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Configuration is valid: %d application(s), cluster %q.\n", len(cfg.Applications), cfg.Cluster.Name)
			return nil
		},
	}
	cmd.Flags().StringVarP(&configPath, "config", "c", envOr("WARD_CONFIG", "ward.hcl"), "configuration file")
	return cmd
}

func runAgent(ctx context.Context, cfg *config.Config, log *slog.Logger) error {
	git, err := gitsrc.New(filepath.Join(cfg.Agent.DataDir, "repos"))
	if err != nil {
		return err
	}
	cluster, err := nomadx.New(cfg.Cluster)
	if err != nil {
		return err
	}
	history, err := reconcile.NewHistoryStore(filepath.Join(cfg.Agent.DataDir, "history"))
	if err != nil {
		return err
	}

	infoCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	info, err := cluster.Info(infoCtx)
	cancel()
	if err != nil {
		log.Warn("cannot reach Nomad yet; Ward will keep retrying", "error", err)
	} else {
		log.Info("connected to Nomad", "address", info.Address, "version", info.Version, "region", info.Region)
	}

	ctrl := reconcile.New(reconcile.Options{
		Config:  cfg,
		Git:     reconcile.FromGit(git),
		Cluster: cluster,
		History: history,
		Logger:  log,
	})

	srv := &http.Server{
		Addr:              cfg.Agent.Listen,
		Handler:           server.New(cfg.Agent, ctrl, log),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("Ward agent started", "version", version.Version, "listen", "http://"+cfg.Agent.Listen,
			"applications", len(cfg.Applications))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	ctrlDone := make(chan struct{})
	go func() {
		ctrl.Run(ctx)
		close(ctrlDone)
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		return fmt.Errorf("HTTP server: %w", err)
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	<-ctrlDone
	return nil
}

func newLogger(level, format string) (*slog.Logger, error) {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("invalid log level %q", level)
	}
	opts := &slog.HandlerOptions{Level: lvl}
	switch format {
	case "text":
		return slog.New(slog.NewTextHandler(os.Stderr, opts)), nil
	case "json":
		return slog.New(slog.NewJSONHandler(os.Stderr, opts)), nil
	default:
		return nil, fmt.Errorf("invalid log format %q", format)
	}
}
