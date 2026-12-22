// Command caravan is the Caravan GitOps agent and its command line client.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"connectrpc.com/connect"
	"github.com/spf13/cobra"

	"github.com/CaravanOss/caravan/internal/client"
	"github.com/CaravanOss/caravan/internal/version"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := newRootCmd().ExecuteContext(ctx); err != nil {
		var exitErr *exitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.code)
		}
		var apiErr *client.Error
		var rpcErr *connect.Error
		if errors.As(err, &apiErr) {
			fmt.Fprintln(os.Stderr, "Error:", apiErr.Message)
		} else if errors.As(err, &rpcErr) && rpcErr.Code() != connect.CodeUnavailable && rpcErr.Code() != connect.CodeUnknown {
			fmt.Fprintln(os.Stderr, "Error:", rpcErr.Message())
		} else {
			fmt.Fprintln(os.Stderr, "Error:", err)
		}
		os.Exit(1)
	}
}

type globalFlags struct {
	addr  string
	token string
}

func newRootCmd() *cobra.Command {
	g := &globalFlags{}
	root := &cobra.Command{
		Use:   "caravan",
		Short: "GitOps continuous delivery for HashiCorp Nomad",
		Long: `Caravan keeps your Nomad clusters in sync with Git.

Run "caravan agent" to start the agent, then open its web UI or use the
"caravan app" commands to inspect and sync applications.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version.Version,
	}
	root.SetVersionTemplate("caravan {{.Version}}\n")

	root.PersistentFlags().StringVar(&g.addr, "addr", envOr("CARAVAN_ADDR", "http://127.0.0.1:9090"), "address of the Caravan agent (env CARAVAN_ADDR)")
	root.PersistentFlags().StringVar(&g.token, "token", os.Getenv("CARAVAN_TOKEN"), "API token (env CARAVAN_TOKEN)")

	root.AddCommand(newAgentCmd(), newValidateCmd(), newAppCmd(g), newTokenCmd(), newServerCmd(), newClusterCmd(g), newVersionCmd())
	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "caravan %s (%s)\n", version.Version, version.Commit)
		},
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
