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

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/internal/agent"
	"github.com/CaravanOss/caravan/internal/agentlink"
	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/configpb"
	"github.com/CaravanOss/caravan/internal/metrics"
	"github.com/CaravanOss/caravan/internal/reconcile"
	"github.com/CaravanOss/caravan/internal/server"
	"github.com/CaravanOss/caravan/internal/store"
	"github.com/CaravanOss/caravan/internal/version"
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
		Short: "Run the Caravan agent",
		Long: `Run the Caravan agent: it watches the Git repositories of the configured
applications, compares them with Nomad and syncs them. It also serves the
web UI and the HTTP API.

Without a configuration file, everything is configured in the web interface
and stored in the data directory. With --config, the file is the only source
of configuration and the web interface shows it read-only.

Environment variables:
  CARAVAN_CONFIG       configuration file (same as --config)
  CARAVAN_LISTEN       listen address (same as --listen)
  CARAVAN_DATA_DIR     data directory (same as --data-dir)
  CARAVAN_API_TOKEN    fixed API token, instead of the generated one
  CARAVAN_SECRET_KEY   key encrypting the secrets saved from the web interface`,
		Example: `  caravan agent                      # configure it in the web interface
  caravan agent --config caravan.hcl    # configure it with a file`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log, err := newLogger(logLevel, logFormat)
			if err != nil {
				return err
			}
			if configPath == "" && !cmd.Flags().Changed("config") {
				if _, err := os.Stat("caravan.hcl"); err == nil {
					configPath = "caravan.hcl"
					log.Info("using caravan.hcl from the current directory")
				}
			}
			a, err := agent.New(agent.Options{
				ConfigFile: configPath,
				Listen:     listen,
				DataDir:    dataDir,
				APIToken:   os.Getenv("CARAVAN_API_TOKEN"),
				SecretKey:  os.Getenv("CARAVAN_SECRET_KEY"),
				Logger:     log,
			})
			if err != nil {
				return err
			}
			return runAgent(cmd.Context(), a, log)
		},
	}
	cmd.Flags().StringVarP(&configPath, "config", "c", os.Getenv("CARAVAN_CONFIG"), "configuration file (env CARAVAN_CONFIG); without it, Caravan is configured in the web interface")
	cmd.Flags().StringVar(&listen, "listen", os.Getenv("CARAVAN_LISTEN"), "address of the API and web UI (env CARAVAN_LISTEN, default "+config.DefaultListen+")")
	cmd.Flags().StringVar(&dataDir, "data-dir", os.Getenv("CARAVAN_DATA_DIR"), "data directory (env CARAVAN_DATA_DIR, default "+config.DefaultDataDir+")")
	cmd.Flags().StringVar(&logLevel, "log-level", envOr("CARAVAN_LOG_LEVEL", "info"), "log level: debug, info, warn or error")
	cmd.Flags().StringVar(&logFormat, "log-format", envOr("CARAVAN_LOG_FORMAT", "text"), "log format: text or json")
	cmd.AddCommand(newAgentJoinCmd())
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
	cmd.Flags().StringVarP(&configPath, "config", "c", envOr("CARAVAN_CONFIG", "caravan.hcl"), "configuration file")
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

  docker exec caravan caravan token reset`,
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
	reset.Flags().StringVar(&dataDir, "data-dir", envOr("CARAVAN_DATA_DIR", config.DefaultDataDir), "data directory of the agent (env CARAVAN_DATA_DIR)")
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
  │ Caravan created an API token. Sign in to the web interface with it: │
  │                                                                  │
  │   %-62s │
  │                                                                  │
  │ It is shown only once. Lost it? Run "caravan token reset".          │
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
			log.Warn("cannot reach Nomad yet; Caravan will keep retrying", "error", err)
		} else {
			log.Info("connected to Nomad", "address", info.Address, "version", info.Version, "region", info.Region)
		}
	}
	metrics.Watch(a)

	// An agent enrolled with "caravan agent join" connects to its control
	// plane; the others work alone, as before.
	if id, err := agentlink.Load(cfg.Agent.DataDir); err == nil {
		if err := a.Manage(); err != nil {
			return err
		}
		host, _ := os.Hostname()
		link := &agentlink.Client{
			DataDir: cfg.Agent.DataDir, Hostname: host, Version: version.Version,
			Logger: log.With("component", "control-plane"),
			Controller: func() agentlink.Controller {
				if c := a.Controller(); c != nil {
					return c
				}
				return nil
			},
			Apply: func(s *v1.ConfigSnapshot) error {
				repos, apps := configpb.FromSnapshot(s)
				return a.ApplyRemote(repos, apps)
			},
		}
		log.Info("enrolled with a control plane", "gateway", id.Gateway, "cluster", id.ClusterName)
		go link.Run(ctx)
	}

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
			Managed:    a.Managed,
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
		log.Info("Caravan agent started", "version", version.Version, "listen", "http://"+cfg.Agent.Listen,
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

func newAgentJoinCmd() *cobra.Command {
	var (
		token, dataDir string
		force          bool
	)
	cmd := &cobra.Command{
		Use:   "join",
		Short: "Enrol this agent with a Caravan control plane (preview)",
		Long: `Enrol this agent with a control plane ("caravan server"), using a single-use
token from "caravan cluster token <cluster>". The agent creates its private
key, which never leaves this machine, and receives a certificate valid for
30 days. Both are stored in <data dir>/controlplane.

The token carries the fingerprint of the control plane's certificate
authority: the agent checks it before sending the token.`,
		Example: `  caravan agent join --token cvnj_...`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if token == "" {
				return errors.New("give the enrollment token with --token (or CARAVAN_ENROLLMENT_TOKEN); create one with \"caravan cluster token <cluster>\"")
			}
			host, _ := os.Hostname()
			id, err := agentlink.Join(cmd.Context(), dataDir, token, host, version.Version, force)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Enrolled as agent %s of cluster %q, through %s.\nIdentity stored in %s.\n",
				id.AgentID, id.ClusterName, id.Gateway, filepath.Join(dataDir, "controlplane"))
			return nil
		},
	}
	cmd.Flags().StringVar(&token, "token", os.Getenv("CARAVAN_ENROLLMENT_TOKEN"), "enrollment token (env CARAVAN_ENROLLMENT_TOKEN)")
	cmd.Flags().StringVar(&dataDir, "data-dir", envOr("CARAVAN_DATA_DIR", config.DefaultDataDir), "data directory of the agent (env CARAVAN_DATA_DIR)")
	cmd.Flags().BoolVar(&force, "force", false, "enrol again, replacing the current identity")
	return cmd
}
