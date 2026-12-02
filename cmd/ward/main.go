// Command ward is the Ward GitOps agent and its command line client.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/Ward-Oss/ward/internal/client"
	"github.com/Ward-Oss/ward/internal/version"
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
		if errors.As(err, &apiErr) {
			fmt.Fprintln(os.Stderr, "Error:", apiErr.Message)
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
		Use:   "ward",
		Short: "GitOps continuous delivery for HashiCorp Nomad",
		Long: `Ward keeps your Nomad clusters in sync with Git.

Run "ward agent" to start the agent, then open its web UI or use the
"ward app" commands to inspect and sync applications.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version.Version,
	}
	root.SetVersionTemplate("ward {{.Version}}\n")

	root.PersistentFlags().StringVar(&g.addr, "addr", envOr("WARD_ADDR", "http://127.0.0.1:8080"), "address of the Ward agent (env WARD_ADDR)")
	root.PersistentFlags().StringVar(&g.token, "token", os.Getenv("WARD_TOKEN"), "API token (env WARD_TOKEN)")

	root.AddCommand(newAgentCmd(), newValidateCmd(), newAppCmd(g), newTokenCmd(), newVersionCmd())
	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "ward %s (%s)\n", version.Version, version.Commit)
		},
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
