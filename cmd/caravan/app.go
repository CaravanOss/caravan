package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/CaravanOss/caravan/internal/client"
	"github.com/CaravanOss/caravan/internal/reconcile"
)

func newAppCmd(g *globalFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "app",
		Aliases: []string{"apps", "application"},
		Short:   "Inspect and sync applications",
	}
	c := func() *client.Client { return client.New(g.addr, g.token) }
	cmd.AddCommand(
		appListCmd(c), appGetCmd(c), appDiffCmd(c), appSyncCmd(c),
		appRefreshCmd(c), appWaitCmd(c), appHistoryCmd(c), appRollbackCmd(c), appPromoteCmd(c),
	)
	return cmd
}

type clientFn func() *client.Client

func appListCmd(c clientFn) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List applications",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			apps, err := c().Applications(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), apps)
			}
			if len(apps) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No application is configured.")
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tSYNC\tHEALTH\tNAMESPACE\tREVISION\tAUTO-SYNC")
			for _, a := range apps {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", a.Name, a.Sync.Status, a.Health.Status,
					a.Destination.Namespace, revision(a), yesNo(a.Policy.AutoSync))
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func appGetCmd(c clientFn) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "get <application>",
		Short: "Show the status of an application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := c().Application(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), a)
			}
			printApp(cmd.OutOrStdout(), a)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func appDiffCmd(c clientFn) *cobra.Command {
	return &cobra.Command{
		Use:   "diff <application>",
		Short: "Show what differs between Git and Nomad",
		Long:  "Show what differs between Git and Nomad. Exits with status 2 when the application is out of sync.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := c().Application(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if a.Sync.Status == reconcile.Synced {
				fmt.Fprintln(out, "No difference: Nomad matches Git.")
				return nil
			}
			for _, r := range a.Resources {
				if r.Sync != reconcile.OutOfSync {
					continue
				}
				printResourceDiff(out, r)
			}
			return errOutOfSync
		},
	}
}

var errOutOfSync = &exitError{code: 2, msg: "the application is out of sync"}

type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

func appSyncCmd(c clientFn) *cobra.Command {
	var (
		req     reconcile.SyncRequest
		wait    bool
		timeout time.Duration
	)
	cmd := &cobra.Command{
		Use:   "sync <application>",
		Short: "Apply the Git state of an application to Nomad",
		Example: `  caravan app sync payments-api
  caravan app sync payments-api --dry-run
  caravan app sync payments-api --prune --wait`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSync(cmd, c(), args[0], req, wait, timeout)
		},
	}
	cmd.Flags().BoolVar(&req.Prune, "prune", false, "delete jobs that were removed from Git")
	cmd.Flags().BoolVar(&req.DryRun, "dry-run", false, "show what would be done without changing anything")
	cmd.Flags().BoolVar(&req.ConfirmPrune, "confirm-prune", false, "allow deleting more jobs than the safety limits")
	cmd.Flags().StringVar(&req.Revision, "revision", "", "sync this commit, branch or tag instead of the latest commit (an older commit is a rollback)")
	cmd.Flags().BoolVar(&wait, "wait", false, "wait for the sync to finish")
	cmd.Flags().DurationVar(&timeout, "timeout", 15*time.Minute, "maximum time to wait")
	return cmd
}

func runSync(cmd *cobra.Command, cl *client.Client, app string, req reconcile.SyncRequest, wait bool, timeout time.Duration) error {
	ctx := cmd.Context()
	// Refresh first so the sync applies the latest commit.
	if err := cl.Refresh(ctx, app); err != nil {
		return err
	}
	id, err := cl.Sync(ctx, app, req)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Sync started (operation %s).\n", id)
	if !wait && !req.DryRun {
		return nil
	}
	op, err := waitOperation(ctx, cl, app, id, timeout)
	if err != nil {
		return err
	}
	for _, s := range op.Steps {
		fmt.Fprintf(out, "  %-9s %-8s %s — %s\n", s.Phase, s.Action, s.Resource, s.Message)
	}
	if op.Phase == reconcile.Failed {
		return errors.New(op.Message)
	}
	fmt.Fprintln(out, op.Message)
	return nil
}

func appRollbackCmd(c clientFn) *cobra.Command {
	var (
		dryRun  bool
		timeout time.Duration
	)
	cmd := &cobra.Command{
		Use:   "rollback <application> <commit>",
		Short: "Deploy an older commit and stay on it",
		Long: `Deploy an older commit of the application and keep it deployed: automatic
syncs do not deploy newer commits until you run "caravan app sync" again.
"caravan app history" lists the commits that were deployed.`,
		Example: `  caravan app history payments-api
  caravan app rollback payments-api 3f2a9c1`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := reconcile.SyncRequest{Revision: args[1], DryRun: dryRun}
			return runSync(cmd, c(), args[0], req, true, timeout)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be done without changing anything")
	cmd.Flags().DurationVar(&timeout, "timeout", 15*time.Minute, "maximum time to wait")
	return cmd
}

func waitOperation(ctx context.Context, cl *client.Client, app, id string, timeout time.Duration) (*reconcile.Operation, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		a, err := cl.Application(ctx, app)
		if err != nil {
			return nil, err
		}
		if op := a.Operation; op != nil && op.ID == id && op.Phase != reconcile.Running {
			return op, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("timed out waiting for operation %s", id)
		case <-time.After(time.Second):
		}
	}
}

func appRefreshCmd(c clientFn) *cobra.Command {
	return &cobra.Command{
		Use:   "refresh <application>",
		Short: "Compare Git and Nomad now",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := c().Refresh(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Refresh queued.")
			return nil
		},
	}
}

func appWaitCmd(c clientFn) *cobra.Command {
	var (
		healthy, synced bool
		timeout         time.Duration
	)
	cmd := &cobra.Command{
		Use:   "wait <application>",
		Short: "Wait until an application is synced and/or healthy",
		Long: `Wait until an application is synced and/or healthy. Useful in CI:

  caravan app sync payments-api
  caravan app wait payments-api --synced --healthy --timeout 10m`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !healthy && !synced {
				healthy, synced = true, true
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			cl := c()
			var last reconcile.Application
			for {
				a, err := cl.Application(ctx, args[0])
				if err == nil {
					last = a
					running := a.Operation != nil && a.Operation.Phase == reconcile.Running
					if !running && (!synced || a.Sync.Status == reconcile.Synced) && (!healthy || a.Health.Status == "Healthy") {
						fmt.Fprintf(cmd.OutOrStdout(), "%s is %s and %s.\n", a.Name, a.Sync.Status, a.Health.Status)
						return nil
					}
					if healthy && a.Health.Status == "Degraded" && !running {
						return fmt.Errorf("%s is degraded: %s", a.Name, a.Health.Message)
					}
				} else if ctx.Err() == nil {
					var apiErr *client.Error
					if errors.As(err, &apiErr) {
						return err
					}
				}
				select {
				case <-ctx.Done():
					return fmt.Errorf("timed out: %s is %s and %s (%s)", args[0], last.Sync.Status, last.Health.Status, last.Health.Message)
				case <-time.After(2 * time.Second):
				}
			}
		},
	}
	cmd.Flags().BoolVar(&healthy, "healthy", false, "wait for the application to be healthy")
	cmd.Flags().BoolVar(&synced, "synced", false, "wait for the application to be synced")
	cmd.Flags().DurationVar(&timeout, "timeout", 10*time.Minute, "maximum time to wait")
	return cmd
}

func appHistoryCmd(c clientFn) *cobra.Command {
	return &cobra.Command{
		Use:   "history <application>",
		Short: "Show past syncs",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ops, err := c().History(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if len(ops) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No sync has run yet.")
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "STARTED\tKIND\tRESULT\tREVISION\tBY\tMESSAGE")
			for _, op := range ops {
				rev := ""
				if op.Revision != nil {
					rev = short(op.Revision.SHA)
				}
				kind := op.Kind
				if op.DryRun {
					kind = "dry run"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", op.StartedAt.Local().Format("2006-01-02 15:04:05"),
					kind, op.Phase, rev, op.InitiatedBy, oneLine(op.Message))
			}
			return tw.Flush()
		},
	}
}

func appPromoteCmd(c clientFn) *cobra.Command {
	return &cobra.Command{
		Use:   "promote <application> <job>",
		Short: "Promote the canaries of a job",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := c().Promote(cmd.Context(), args[0], args[1]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Canaries of %s promoted.\n", args[1])
			return nil
		},
	}
}

func printApp(w io.Writer, a reconcile.Application) {
	fmt.Fprintf(w, "Name:        %s\n", a.Name)
	fmt.Fprintf(w, "Project:     %s\n", a.Project)
	fmt.Fprintf(w, "Source:      %s (%s) %s\n", a.Source.Repo, a.Source.Revision, a.Source.Path)
	fmt.Fprintf(w, "Destination: %s / %s\n", a.Destination.Cluster, a.Destination.Namespace)
	fmt.Fprintf(w, "Sync:        %s", a.Sync.Status)
	if a.Sync.Target != nil {
		fmt.Fprintf(w, " — Git is at %s %q", short(a.Sync.Target.SHA), oneLine(a.Sync.Target.Message))
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Health:      %s — %s\n", a.Health.Status, a.Health.Message)
	fmt.Fprintf(w, "Auto-sync:   %s (prune: %s, self-heal: %s)\n", yesNo(a.Policy.AutoSync), yesNo(a.Policy.Prune), yesNo(a.Policy.SelfHeal))
	if op := a.Operation; op != nil {
		fmt.Fprintf(w, "Last sync:   %s at %s — %s\n", op.Phase, op.StartedAt.Local().Format("2006-01-02 15:04:05"), oneLine(op.Message))
	}
	for _, c := range a.Conditions {
		fmt.Fprintf(w, "\n%s: %s\n  %s\n", strings.ToUpper(string(c.Type)), c.Title, c.Message)
	}
	if len(a.Resources) > 0 {
		fmt.Fprintln(w)
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "JOB\tTYPE\tSYNC\tHEALTH\tALLOCS\tMESSAGE")
		for _, r := range a.Resources {
			name := r.Name
			if r.Hook != "" {
				name += " (" + r.Hook + " hook)"
			}
			if r.Orphan {
				name += " (removed from Git)"
			}
			allocs := fmt.Sprintf("%d/%d running", r.Allocations.Running, r.Allocations.Desired)
			if r.Type == "batch" || r.Type == "sysbatch" {
				allocs = fmt.Sprintf("%d done", r.Allocations.Complete)
			}
			if r.Hook != "" || !r.Exists {
				allocs = "-"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", name, r.Type, r.Sync, r.Health.Status, allocs, oneLine(r.Health.Message))
		}
		_ = tw.Flush()
	}
}

func printResourceDiff(w io.Writer, r reconcile.Resource) {
	switch {
	case r.Orphan:
		fmt.Fprintf(w, "- job %q (removed from Git, will be stopped by a sync with --prune)\n\n", r.Name)
		return
	case !r.Exists:
		fmt.Fprintf(w, "+ job %q (new, from %s)\n", r.Name, r.File)
	default:
		fmt.Fprintf(w, "~ job %q (%s)\n", r.Name, r.File)
	}
	for _, c := range r.Changes {
		switch c.Type {
		case "Added":
			fmt.Fprintf(w, "    + %s: %s\n", c.Path, c.New)
		case "Deleted":
			fmt.Fprintf(w, "    - %s: %s\n", c.Path, c.Old)
		default:
			fmt.Fprintf(w, "    ~ %s: %q => %q\n", c.Path, c.Old, c.New)
		}
	}
	for _, i := range r.Impact {
		fmt.Fprintf(w, "    » %s\n", i)
	}
	for _, p := range r.PlacementFailures {
		fmt.Fprintf(w, "    ! %s\n", p)
	}
	fmt.Fprintln(w)
}

func revision(a reconcile.Application) string {
	if a.Sync.Target == nil {
		return a.Source.Revision
	}
	return a.Source.Revision + "@" + short(a.Sync.Target.SHA)
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 100 {
		s = s[:97] + "..."
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
