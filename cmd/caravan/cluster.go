package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"connectrpc.com/connect"
	"github.com/spf13/cobra"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/gen/caravan/v1/caravanv1connect"
	"github.com/CaravanOss/caravan/internal/reconcile"
)

func newClusterCmd(g *globalFlags) *cobra.Command {
	var server string
	cmd := &cobra.Command{
		Use:     "cluster",
		Aliases: []string{"clusters"},
		Short:   "Manage the clusters of the control plane (preview)",
		Long: `Manage the Nomad clusters of a Caravan control plane ("caravan server") and
enrol their agents. Use the administrator token with --token or CARAVAN_TOKEN.`,
	}
	cmd.PersistentFlags().StringVar(&server, "server", envOr("CARAVAN_SERVER", "http://127.0.0.1:9080"), "address of the control plane API (env CARAVAN_SERVER)")
	c := func() caravanv1connect.ClusterServiceClient {
		return caravanv1connect.NewClusterServiceClient(http.DefaultClient, strings.TrimSuffix(server, "/"),
			connect.WithInterceptors(withToken(g.token)))
	}

	list := &cobra.Command{
		Use: "list", Aliases: []string{"ls"}, Short: "List the clusters and their agents", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			resp, err := c().ListClusters(cmd.Context(), connect.NewRequest(&v1.ListClustersRequest{}))
			if err != nil {
				return err
			}
			if len(resp.Msg.Clusters) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), `No cluster yet. Create one with "caravan cluster create <name>".`)
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tAGENTS\tLABELS\tCREATED")
			for _, cl := range resp.Msg.Clusters {
				fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", cl.Name, len(cl.Agents), labels(cl.Labels), cl.CreatedAt.AsTime().Local().Format(time.DateTime))
			}
			return tw.Flush()
		},
	}

	var labelFlags []string
	create := &cobra.Command{
		Use: "create <name>", Short: "Create a cluster", Args: cobra.ExactArgs(1),
		Example: `  caravan cluster create prod-eu --label env=prod --label region=eu`,
		RunE: func(cmd *cobra.Command, args []string) error {
			lbls := map[string]string{}
			for _, l := range labelFlags {
				k, v, ok := strings.Cut(l, "=")
				if !ok || k == "" {
					return fmt.Errorf("invalid label %q: use key=value", l)
				}
				lbls[k] = v
			}
			if _, err := c().CreateCluster(cmd.Context(), connect.NewRequest(&v1.CreateClusterRequest{Name: args[0], Labels: lbls})); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Cluster %q created. Enrol its agent with a token from \"caravan cluster token %s\".\n", args[0], args[0])
			return nil
		},
	}
	create.Flags().StringArrayVar(&labelFlags, "label", nil, "label as key=value (repeatable)")

	del := &cobra.Command{
		Use: "delete <name>", Short: "Delete a cluster and forget its agents", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := c().DeleteCluster(cmd.Context(), connect.NewRequest(&v1.DeleteClusterRequest{Name: args[0]})); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Cluster %q deleted.\n", args[0])
			return nil
		},
	}

	var ttl time.Duration
	token := &cobra.Command{
		Use: "token <cluster>", Short: "Create a single-use token to enrol an agent", Args: cobra.ExactArgs(1),
		Long: `Create a single-use enrollment token for an agent of the cluster. Run, where
the agent runs:

  caravan agent join --token <token>

The token holds the gateway address and the fingerprint of Caravan's
certificate authority, so the agent can check it reaches the right server.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := c().CreateEnrollmentToken(cmd.Context(), connect.NewRequest(&v1.CreateEnrollmentTokenRequest{
				Cluster: args[0], TtlSeconds: int64(ttl / time.Second),
			}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintln(out, resp.Msg.Token)
			fmt.Fprintf(cmd.ErrOrStderr(), "\nSingle use, valid until %s. Where the agent of %q runs:\n\n  caravan agent join --token <the token above>\n",
				resp.Msg.ExpiresAt.AsTime().Local().Format(time.DateTime), args[0])
			return nil
		},
	}
	token.Flags().DurationVar(&ttl, "ttl", time.Hour, "how long the token can be used (at most 168h)")

	get := &cobra.Command{
		Use: "get <name>", Short: "Show a cluster, its agents and its applications", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := c().GetCluster(cmd.Context(), connect.NewRequest(&v1.GetClusterRequest{Name: args[0]}))
			if err != nil {
				return err
			}
			apps, err := c().ListApplicationStatuses(cmd.Context(), connect.NewRequest(&v1.ListApplicationStatusesRequest{Cluster: args[0]}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Cluster  %s\nLabels   %s\n\n", cl.Msg.Cluster.Name, labels(cl.Msg.Cluster.Labels))
			if len(cl.Msg.Cluster.Agents) == 0 {
				fmt.Fprintf(out, "No agent enrolled. Create a token with \"caravan cluster token %s\".\n", args[0])
			} else {
				tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
				fmt.Fprintln(tw, "AGENT\tHOST\tVERSION\tSTATE\tCONFIGURATION\tCERTIFICATE EXPIRES")
				for _, a := range cl.Msg.Cluster.Agents {
					state := "disconnected"
					if a.Connected {
						state = "connected"
					} else if a.LastSeenAt != nil {
						state = "last seen " + a.LastSeenAt.AsTime().Local().Format(time.DateTime)
					} else {
						state = "never connected"
					}
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", a.Id[:8], a.Hostname, a.Version, state,
						configState(cl.Msg.Cluster.ConfigVersion, a), a.CertificateExpiresAt.AsTime().Local().Format(time.DateOnly))
				}
				_ = tw.Flush()
				for _, a := range cl.Msg.Cluster.Agents {
					if a.ConfigError != "" {
						fmt.Fprintf(out, "\nAgent %s refused configuration %d: %s\n", a.Id[:8], cl.Msg.Cluster.ConfigVersion, a.ConfigError)
					}
				}
			}
			fmt.Fprintln(out)
			if len(apps.Msg.Applications) == 0 {
				fmt.Fprintln(out, "No application reported yet.")
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "APPLICATION\tSYNC\tHEALTH\tNAMESPACE\tREVISION\tAUTO-SYNC")
			for _, a := range apps.Msg.Applications {
				rev := a.TargetRevision
				if len(rev) > 7 {
					rev = rev[:7]
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", a.Name, a.SyncStatus, a.HealthStatus, a.Namespace, orDash(rev), yesNo(a.AutoSync))
			}
			return tw.Flush()
		},
	}

	var dryRun, prune, confirmPrune bool
	var revision string
	syncCmd := &cobra.Command{
		Use: "sync <cluster> <application>", Short: "Ask the cluster's agent to sync an application", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := c().SyncApplication(cmd.Context(), connect.NewRequest(&v1.SyncApplicationRequest{
				Cluster: args[0], Application: args[1], DryRun: dryRun, Prune: prune, ConfirmPrune: confirmPrune, Revision: revision,
			}))
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Sync of %q started on cluster %q (operation %s).\n", args[1], args[0], resp.Msg.OperationId)
			if !dryRun {
				return nil
			}
			return printDryRun(cmd, c(), args[0], args[1], resp.Msg.OperationId)
		},
	}
	syncCmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would change without changing anything")
	syncCmd.Flags().BoolVar(&prune, "prune", false, "also stop the jobs removed from Git")
	syncCmd.Flags().BoolVar(&confirmPrune, "confirm-prune", false, "allow deleting more jobs than the safety limits")
	syncCmd.Flags().StringVar(&revision, "revision", "", "sync this commit, branch or tag instead of the latest commit (a rollback)")

	refresh := &cobra.Command{
		Use: "refresh <cluster> <application>", Short: "Ask the cluster's agent to compare an application with Git now", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := c().RefreshApplication(cmd.Context(), connect.NewRequest(&v1.RefreshApplicationRequest{Cluster: args[0], Application: args[1]})); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Refresh of %q requested on cluster %q.\n", args[1], args[0])
			return nil
		},
	}

	cmd.AddCommand(list, get, create, del, token, syncCmd, refresh, newClusterAppCmd(&server, g), newClusterRepoCmd(&server, g))
	return cmd
}

// dryRunTimeout is how long to wait for the result of a dry run.
const dryRunTimeout = 2 * time.Minute

// printDryRun waits for a dry run to end and prints what a sync would do.
func printDryRun(cmd *cobra.Command, c caravanv1connect.ClusterServiceClient, cluster, app, id string) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), dryRunTimeout)
	defer cancel()
	for {
		resp, err := c.ListApplicationStatuses(ctx, connect.NewRequest(&v1.ListApplicationStatusesRequest{Cluster: cluster, Application: app}))
		if err != nil && ctx.Err() == nil {
			return err
		}
		if err == nil && len(resp.Msg.Applications) == 1 {
			if op := resp.Msg.Applications[0].Operation; op != nil && op.Id == id && op.FinishedAt != nil {
				for _, s := range op.Steps {
					fmt.Fprintf(cmd.OutOrStdout(), "  %-10s %-9s %s  %s\n", s.Action, s.Phase, s.Resource, s.Message)
				}
				if op.Phase == string(reconcile.Failed) {
					return errors.New(op.Message)
				}
				fmt.Fprintln(cmd.OutOrStdout(), op.Message)
				return nil
			}
		}
		select {
		case <-ctx.Done():
			if cmd.Context().Err() != nil {
				return cmd.Context().Err()
			}
			return fmt.Errorf("the agent did not report the result within %s; it may be busy, or older than this version: see the application's history on the agent", dryRunTimeout)
		case <-time.After(time.Second):
		}
	}
}

func withToken(token string) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if token != "" {
				req.Header().Set("Authorization", "Bearer "+token)
			}
			return next(ctx, req)
		}
	}
}

func labels(m map[string]string) string {
	if len(m) == 0 {
		return "-"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + m[k]
	}
	return strings.Join(parts, ",")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
