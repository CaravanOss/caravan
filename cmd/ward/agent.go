package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/Ward-Oss/ward/internal/agent"
	"github.com/Ward-Oss/ward/internal/config"
	"github.com/Ward-Oss/ward/internal/metrics"
	"github.com/Ward-Oss/ward/internal/reconcile"
	"github.com/Ward-Oss/ward/internal/server"
	"github.com/Ward-Oss/ward/internal/store"
	"github.com/Ward-Oss/ward/internal/version"
)

func newAgentCmd() *cobra.Command {
	var (
		configPath string
		listen     string
		dataDir    string
		logLevel   string
		logFormat  string
	)
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Run the Ward agent",
		Long: `Run the Ward agent: it watches the Git repositories of the configured
applications, compares them with Nomad and syncs them. It also serves the
web UI and the HTTP API.

Without a configuration file, everything is configured in the web interface
and stored in the data directory. With --config, the file is the only source
of configuration and the web interface shows it read-only.

Environment variables:
  WARD_CONFIG       configuration file (same as --config)
  WARD_LISTEN       listen address (same as --listen)
  WARD_DATA_DIR     data directory (same as --data-dir)
  WARD_API_TOKEN    fixed API token, instead of the generated one
  WARD_SECRET_KEY   key encrypting the secrets saved from the web interface`,
		Example: `  ward agent                      # configure it in the web interface
  ward agent --config ward.hcl    # configure it with a file`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log, err := newLogger(logLevel, logFormat)
			if err != nil {
				return err
			}
			if configPath == "" && !cmd.Flags().Changed("config") {
				if _, err := os.Stat("ward.hcl"); err == nil {
					configPath = "ward.hcl"
					log.Info("using ward.hcl from the current directory")
				}
			}
			a, err := agent.New(agent.Options{
				ConfigFile: configPath,
				Listen:     listen,
				DataDir:    dataDir,
				APIToken:   os.Getenv("WARD_API_TOKEN"),
				SecretKey:  os.Getenv("WARD_SECRET_KEY"),
				Logger:     log,
			})
			if err != nil {
				return err
			}
			return runAgent(cmd.Context(), a, log)
		},
	}
	cmd.Flags().StringVarP(&configPath, "config", "c", os.Getenv("WARD_CONFIG"), "configuration file (env WARD_CONFIG); without it, Ward is configured in the web interface")
	cmd.Flags().StringVar(&listen, "listen", os.Getenv("WARD_LISTEN"), "address of the API and web UI (env WARD_LISTEN, default "+config.DefaultListen+")")
	cmd.Flags().StringVar(&dataDir, "data-dir", os.Getenv("WARD_DATA_DIR"), "data directory (env WARD_DATA_DIR, default "+config.DefaultDataDir+")")
	cmd.Flags().StringVar(&logLevel, "log-level", envOr("WARD_LOG_LEVEL", "info"), "log level: debug, info, warn or error")
	cmd.Flags().StringVar(&logFormat, "log-format", envOr("WARD_LOG_FORMAT", "text"), "log format: text or json")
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

func newTokenCmd() *cobra.Command {
	var dataDir string
	cmd := &cobra.Command{
		Use:   "token",
		Short: "Manage the API token of an agent configured in the web interface",
	}
	reset := &cobra.Command{
		Use:   "reset",
		Short: "Create a new API token, replacing the current one",
		Long: `Create a new API token for the agent using this data directory and print it.
The previous token stops working at once. Run it on the machine (or in the
container) of the agent, for example:

  docker exec ward ward token reset`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			tokens, err := store.OpenTokens(dataDir, "")
			if err != nil {
				return err
			}
			tok, err := tokens.Rotate()
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), tok)
			return nil
		},
	}
	reset.Flags().StringVar(&dataDir, "data-dir", envOr("WARD_DATA_DIR", config.DefaultDataDir), "data directory of the agent (env WARD_DATA_DIR)")
	cmd.AddCommand(reset)
	return cmd
}

func runAgent(ctx context.Context, a *agent.Agent, log *slog.Logger) error {
	cfg := a.Config()

	if tok, err := a.FirstToken(); err != nil {
		return fmt.Errorf("creating the API token: %w", err)
	} else if tok != "" {
		fmt.Fprintf(os.Stderr, `
  ┌──────────────────────────────────────────────────────────────────┐
  │ Ward created an API token. Sign in to the web interface with it: │
  │                                                                  │
  │   %-62s │
  │                                                                  │
  │ It is shown only once. Lost it? Run "ward token reset".          │
  └──────────────────────────────────────────────────────────────────┘

`, tok)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	agentDone := make(chan struct{})
	go func() {
		a.Run(ctx)
		close(agentDone)
	}()

	if ctrl := waitController(a); ctrl != nil {
		infoCtx, cancelInfo := context.WithTimeout(ctx, 5*time.Second)
		info, err := ctrl.ClusterInfo(infoCtx)
		cancelInfo()
		if err != nil {
			log.Warn("cannot reach Nomad yet; Ward will keep retrying", "error", err)
		} else {
			log.Info("connected to Nomad", "address", info.Address, "version", info.Version, "region", info.Region)
		}
	}
	metrics.Watch(a)

	srv := &http.Server{
		Addr: cfg.Agent.Listen,
		Handler: server.New(server.Options{
			Agent: func() config.Agent { return a.Config().Agent },
			Controller: func() server.Controller {
				if c := a.Controller(); c != nil {
					return c
				}
				return nil
			},
			Admin:      a,
			Auth:       a,
			Mode:       a.Mode(),
			Configured: a.Configured,
			UI:         cfg.Agent.UI,
			Logger:     log,
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		source := "web interface"
		if a.Mode() == agent.ModeFile {
			source = a.ConfigFile()
		}
		log.Info("Ward agent started", "version", version.Version, "listen", "http://"+cfg.Agent.Listen,
			"configuration", source, "applications", len(cfg.Applications))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		cancel()
		<-agentDone
		return fmt.Errorf("HTTP server: %w", err)
	}
	log.Info("shutting down")
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	_ = srv.Shutdown(shutdownCtx)
	<-agentDone
	return nil
}

// waitController waits briefly for the agent to start its controller.
func waitController(a *agent.Agent) *reconcile.Controller {
	for i := 0; i < 50; i++ {
		if c := a.Controller(); c != nil {
			return c
		}
		time.Sleep(10 * time.Millisecond)
	}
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
