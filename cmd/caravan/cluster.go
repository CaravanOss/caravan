package main

import (
	"context"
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

	cmd.AddCommand(list, create, del, token)
	return cmd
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
