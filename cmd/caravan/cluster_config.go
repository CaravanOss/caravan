package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"

	"connectrpc.com/connect"
	"github.com/spf13/cobra"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/gen/caravan/v1/caravanv1connect"
)

// configState says whether an agent runs the cluster's configuration.
func configState(want int64, a *v1.Agent) string {
	switch {
	case a.ConfigError != "":
		return "refused"
	case a.ConfigVersion == want:
		return fmt.Sprintf("up to date (v%d)", want)
	case a.ConfigVersion == 0:
		return "not received"
	default:
		return fmt.Sprintf("v%d, behind v%d", a.ConfigVersion, want)
	}
}

func newClusterAppCmd(server *string, g *globalFlags) *cobra.Command {
	c := func() caravanv1connect.ApplicationServiceClient {
		return caravanv1connect.NewApplicationServiceClient(http.DefaultClient, strings.TrimSuffix(*server, "/"),
			connect.WithInterceptors(withToken(g.token)))
	}
	cmd := &cobra.Command{
		Use: "app", Aliases: []string{"apps"}, Short: "Manage the applications the agents deploy",
		Long: `Manage the applications of the control plane. Each runs on one cluster; its
agent receives it within seconds.`,
	}

	var cluster string
	list := &cobra.Command{
		Use: "list", Aliases: []string{"ls"}, Short: "List the applications", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			resp, err := c().ListApplications(cmd.Context(), connect.NewRequest(&v1.ListApplicationsRequest{Cluster: cluster}))
			if err != nil {
				return err
			}
			if len(resp.Msg.Applications) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), `No application yet. Create one with "caravan cluster app create".`)
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tCLUSTER\tREPOSITORY\tPATH\tREVISION\tNAMESPACE\tAUTO-SYNC")
			for _, a := range resp.Msg.Applications {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", a.Name, a.Cluster, a.Repo, orDash(a.Path), orDash(a.Revision),
					orDash(a.Namespace), yesNo(a.SyncPolicy.GetAutoSync()))
			}
			return tw.Flush()
		},
	}
	list.Flags().StringVar(&cluster, "cluster", "", "only the applications of this cluster")

	app := &v1.Application{SyncPolicy: &v1.SyncPolicy{}}
	var vars []string
	put := &cobra.Command{
		Use: "create <name>", Aliases: []string{"update"}, Short: "Create or replace an application", Args: cobra.ExactArgs(1),
		Example: `  caravan cluster app create web --cluster prod-eu \
    --repo https://github.com/acme/deploy.git --path apps/web --revision main \
    --namespace web --create-namespace --auto-sync --prune --self-heal`,
		RunE: func(cmd *cobra.Command, args []string) error {
			app.Name = args[0]
			app.Vars = map[string]string{}
			for _, v := range vars {
				k, val, ok := strings.Cut(v, "=")
				if !ok {
					return fmt.Errorf("--var %q: write it as name=value", v)
				}
				app.Vars[k] = val
			}
			resp, err := c().PutApplication(cmd.Context(), connect.NewRequest(&v1.PutApplicationRequest{Application: app}))
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Application %q saved; the agent of %q receives it within seconds.\n", resp.Msg.Application.Name, resp.Msg.Application.Cluster)
			return nil
		},
	}
	f := put.Flags()
	f.StringVar(&app.Cluster, "cluster", "", "the cluster that runs it (required)")
	f.StringVar(&app.Repo, "repo", "", "Git URL of the repository (required)")
	f.StringVar(&app.Revision, "revision", "", "branch, tag or commit (default: the default branch)")
	f.StringVar(&app.Path, "path", "", "directory of the job files in the repository")
	f.StringSliceVar(&app.Include, "include", nil, "file patterns to render (default: *.nomad.hcl, *.nomad, *.nomad.json)")
	f.StringSliceVar(&app.VarFiles, "var-file", nil, "variable files, relative to the path")
	f.StringArrayVar(&vars, "var", nil, "a variable, as name=value (repeatable)")
	f.StringVar(&app.Namespace, "namespace", "", "Nomad namespace of the jobs")
	f.StringVar(&app.Project, "project", "", "project of the application")
	f.BoolVar(&app.SyncPolicy.AutoSync, "auto-sync", false, "sync each new commit")
	f.BoolVar(&app.SyncPolicy.Prune, "prune", false, "with --auto-sync, stop jobs removed from Git")
	f.BoolVar(&app.SyncPolicy.SelfHeal, "self-heal", false, "with --auto-sync, undo changes made outside Git")
	f.BoolVar(&app.SyncPolicy.CreateNamespace, "create-namespace", false, "create the namespace if it is missing")
	f.BoolVar(&app.SyncPolicy.AdoptExisting, "adopt-existing", false, "manage jobs that already exist in Nomad")
	_ = put.MarkFlagRequired("cluster")
	_ = put.MarkFlagRequired("repo")

	del := &cobra.Command{
		Use: "delete <name>", Aliases: []string{"rm"}, Short: "Delete an application; its jobs keep running", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := c().DeleteApplication(cmd.Context(), connect.NewRequest(&v1.DeleteApplicationRequest{Name: args[0]})); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Application %q deleted. Its jobs keep running in Nomad, no longer managed.\n", args[0])
			return nil
		},
	}
	cmd.AddCommand(list, put, del)
	return cmd
}

func newClusterRepoCmd(server *string, g *globalFlags) *cobra.Command {
	c := func() caravanv1connect.RepositoryServiceClient {
		return caravanv1connect.NewRepositoryServiceClient(http.DefaultClient, strings.TrimSuffix(*server, "/"),
			connect.WithInterceptors(withToken(g.token)))
	}
	cmd := &cobra.Command{
		Use: "repo", Aliases: []string{"repos", "repository"}, Short: "Manage the credentials of Git repositories",
		Long: `Manage the Git repositories of the control plane and their credentials. Public
repositories need none. An agent receives the credentials of the repositories its
applications use, and no others.`,
	}

	list := &cobra.Command{
		Use: "list", Aliases: []string{"ls"}, Short: "List the repositories", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			resp, err := c().ListRepositories(cmd.Context(), connect.NewRequest(&v1.ListRepositoriesRequest{}))
			if err != nil {
				return err
			}
			if len(resp.Msg.Repositories) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), `No repository yet. Add one with "caravan cluster repo add".`)
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tURL\tCREDENTIALS")
			for _, r := range resp.Msg.Repositories {
				creds := "none"
				switch {
				case r.SshKeySet:
					creds = "SSH key"
				case r.PasswordSet:
					creds = "password for " + orDash(r.Username)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\n", r.Name, r.Url, creds)
			}
			return tw.Flush()
		},
	}

	repo := &v1.Repository{}
	var passwordStdin bool
	var sshKeyFile string
	add := &cobra.Command{
		Use: "add <name>", Aliases: []string{"update"}, Short: "Add or replace a repository", Args: cobra.ExactArgs(1),
		Example: `  echo "$GITHUB_TOKEN" | caravan cluster repo add deploy \
    --url https://github.com/acme/deploy.git --username x-access-token --password-stdin
  caravan cluster repo add infra --url git@github.com:acme/infra.git --ssh-key-file ~/.ssh/deploy`,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo.Name = args[0]
			if passwordStdin {
				b, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return err
				}
				p := strings.TrimSpace(string(b))
				if p == "" {
					return errors.New("--password-stdin: nothing was read")
				}
				repo.Password = &p
			}
			if sshKeyFile != "" {
				b, err := os.ReadFile(sshKeyFile)
				if err != nil {
					return err
				}
				k := string(b)
				repo.SshKey = &k
			}
			if _, err := c().PutRepository(cmd.Context(), connect.NewRequest(&v1.PutRepositoryRequest{Repository: repo})); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Repository %q saved.\n", repo.Name)
			return nil
		},
	}
	add.Flags().StringVar(&repo.Url, "url", "", "Git URL, as the applications write it (required)")
	add.Flags().StringVar(&repo.Username, "username", "", "user name, for HTTPS")
	add.Flags().BoolVar(&passwordStdin, "password-stdin", false, "read the password or access token from the standard input")
	add.Flags().StringVar(&sshKeyFile, "ssh-key-file", "", "private key, for SSH")
	_ = add.MarkFlagRequired("url")

	del := &cobra.Command{
		Use: "delete <name>", Aliases: []string{"rm"}, Short: "Delete a repository no application uses", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := c().DeleteRepository(cmd.Context(), connect.NewRequest(&v1.DeleteRepositoryRequest{Name: args[0]})); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Repository %q deleted.\n", args[0])
			return nil
		},
	}
	cmd.AddCommand(list, add, del)
	return cmd
}
