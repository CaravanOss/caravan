package main

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/spf13/cobra"

	"github.com/CaravanOss/caravan/internal/controlplane"
	"github.com/CaravanOss/caravan/internal/version"
)

func newServerCmd() *cobra.Command {
	var (
		listen, gatewayListen, gatewayURL, databaseURL string
		logLevel, logFormat                            string
	)
	cmd := &cobra.Command{
		Use:   "server",
		Short: "Run the Caravan control plane (preview)",
		Long: `Run the Caravan control plane. It keeps the clusters of Caravan in PostgreSQL
and enrols the agents that run in them. It serves:

  - the API, on --listen, for the CLI and automation;
  - the agent gateway, on --gateway-listen, over TLS with Caravan's own
    certificate authority. Agents connect to it; it never connects to them.

This is a preview: clusters can be created and agents enrolled, but agents do
not take their applications from the control plane yet.

On the first start, it creates the certificate authority and prints an
administrator API token once. Lost it? Run "caravan server token reset".

Environment variables:
  CARAVAN_DATABASE_URL     PostgreSQL connection string (required)
  CARAVAN_SECRET_KEY       key encrypting secrets in the database, at least 32
                           characters, the same on every server (required)
  CARAVAN_GATEWAY_URL      address agents use to reach the gateway (required)
  CARAVAN_ADMIN_TOKEN      fixed administrator token, instead of a generated one
  CARAVAN_LISTEN           same as --listen
  CARAVAN_GATEWAY_LISTEN   same as --gateway-listen`,
		Example: `  export CARAVAN_DATABASE_URL=postgres://caravan:secret@db:5432/caravan
  export CARAVAN_SECRET_KEY=$(openssl rand -hex 32)
  caravan server --gateway-url https://caravan.example.com:9443`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log, err := newLogger(logLevel, logFormat)
			if err != nil {
				return err
			}
			if databaseURL == "" {
				return errors.New("set the PostgreSQL connection string with --database-url or CARAVAN_DATABASE_URL")
			}
			if gatewayURL == "" {
				return errors.New("set the address agents use to reach the gateway with --gateway-url or CARAVAN_GATEWAY_URL, for example https://caravan.example.com:9443")
			}
			ctx := cmd.Context()
			srv, token, err := controlplane.New(ctx, controlplane.Options{
				DatabaseURL: databaseURL, SecretKey: envOr("CARAVAN_SECRET_KEY", ""),
				AdminToken: envOr("CARAVAN_ADMIN_TOKEN", ""), GatewayURL: gatewayURL, Logger: log,
			})
			if err != nil {
				return err
			}
			defer srv.Close()
			api, err := net.Listen("tcp", listen)
			if err != nil {
				return err
			}
			gw, err := net.Listen("tcp", gatewayListen)
			if err != nil {
				api.Close()
				return err
			}
			if token != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "\nAdministrator API token (shown once):\n\n  %s\n\nUse it with --token or CARAVAN_TOKEN. Lost it? Run \"caravan server token reset\".\n\n", token)
			}
			log.Info("Caravan control plane started", "version", version.Version, "api", "http://"+listen,
				"gateway", gatewayURL, "gateway_listen", gatewayListen, "ca_fingerprint", srv.CAFingerprint())
			return srv.Serve(ctx, api, gw)
		},
	}
	f := cmd.Flags()
	f.StringVar(&listen, "listen", envOr("CARAVAN_LISTEN", "127.0.0.1:9080"), "address of the API (env CARAVAN_LISTEN)")
	f.StringVar(&gatewayListen, "gateway-listen", envOr("CARAVAN_GATEWAY_LISTEN", ":9443"), "address of the agent gateway (env CARAVAN_GATEWAY_LISTEN)")
	f.StringVar(&gatewayURL, "gateway-url", envOr("CARAVAN_GATEWAY_URL", ""), "URL agents use to reach the gateway (env CARAVAN_GATEWAY_URL)")
	f.StringVar(&databaseURL, "database-url", envOr("CARAVAN_DATABASE_URL", ""), "PostgreSQL connection string (env CARAVAN_DATABASE_URL)")
	f.StringVar(&logLevel, "log-level", "info", "log level: debug, info, warn or error")
	f.StringVar(&logFormat, "log-format", "text", "log format: text or json")
	cmd.AddCommand(newServerTokenCmd())
	return cmd
}

func newServerTokenCmd() *cobra.Command {
	var databaseURL string
	cmd := &cobra.Command{Use: "token", Short: "Manage the administrator API token of the control plane"}
	reset := &cobra.Command{
		Use:   "reset",
		Short: "Create a new administrator token, replacing the current ones",
		Long: `Create a new administrator API token and print it. The previous tokens stop
working at once. It needs access to the control plane's database.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if databaseURL == "" {
				return errors.New("set the PostgreSQL connection string with --database-url or CARAVAN_DATABASE_URL")
			}
			log, _ := newLogger("warn", "text")
			tok, err := controlplane.ResetAdminTokenAt(context.WithoutCancel(cmd.Context()), databaseURL, log)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), tok)
			return nil
		},
	}
	reset.Flags().StringVar(&databaseURL, "database-url", envOr("CARAVAN_DATABASE_URL", ""), "PostgreSQL connection string (env CARAVAN_DATABASE_URL)")
	cmd.AddCommand(reset)
	return cmd
}
