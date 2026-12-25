package main

import (
	"log/slog"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/w4jnl/vink/internal/cli"
	"github.com/w4jnl/vink/internal/logging"
	"github.com/w4jnl/vink/internal/version"
)

// globals are the flags every subcommand accepts.
type globals struct {
	debug bool
	color string
}

func newRootCmd() *cobra.Command {
	g := &globals{}
	root := &cobra.Command{
		Use:           "vink",
		Short:         "vink · " + version.Tagline,
		Long:          "vink is a self-hosted heartbeat and uptime monitor. Jobs ping it, and it probes services.",
		Version:       version.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			mode, err := logging.ParseColorMode(g.color)
			if err != nil {
				return err
			}
			// Client and admin commands print results, not logs: warn unless -d.
			// serve replaces this with the configured level.
			logger := logging.New(logging.Options{Debug: g.debug, Level: "warn", Color: mode, Out: cmd.ErrOrStderr()})
			// The default logger is the one process-wide setting we allow, so
			// library code that logs through slog lands in the same handler.
			slog.SetDefault(logger)
			cmd.SetContext(logging.WithLogger(cmd.Context(), logger))
			return nil
		},
	}
	root.SetVersionTemplate("vink {{.Version}}\n")
	pf := root.PersistentFlags()
	pf.BoolVarP(&g.debug, "debug", "d", false, "debug logging with colour")
	pf.StringVar(&g.color, "color", "auto", "colour output: auto, always or never")

	root.AddCommand(newVersionCmd(g), newMigrateCmd(), newServeCmd(g), newAgentCmd(g), newAdminCmd(g), newCtxCmd(g),
		newLsCmd(g), newGetCmd(g), newLogsCmd(g), newStatusCmd(g), newProjectsCmd(g), newUptimeCmd(g), newPagesCmd(g), newAckCmd(g), newPingCmd(g), newRunCmd(g),
		newApplyCmd(g), newExportCmd(g), newImportCmd(g),
		newActionCmd(g, "pause", "Pause a monitor", "pause"), newActionCmd(g, "resume", "Resume a paused monitor", "resume"), newActionCmd(g, "check", "Run a pull monitor's check now", "check"))
	addCompletions(root, g)
	return root
}

// refuseUnknown makes a group command (ctx, admin org) a user error when
// the word after it is not one of its subcommands. cobra prints the help
// and exits 0, so a script with a typo carries on. The root does this
// itself; the bare group command still prints its help.
func refuseUnknown(c *cobra.Command) {
	if !c.HasParent() || !c.HasSubCommands() || c.Runnable() {
		return
	}
	c.SuggestionsMinimumDistance = 2
	c.Args = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return pflag.ErrHelp
		}
		hint := ""
		if s := cmd.SuggestionsFor(args[0]); len(s) > 0 {
			hint = "; did you mean " + strings.Join(s, " or ") + "?"
		}
		return cli.UserError("unknown command %q for %q%s (%s --help lists them)", args[0], cmd.CommandPath(), hint, cmd.CommandPath())
	}
	// only a runnable command has its arguments checked
	c.RunE = func(*cobra.Command, []string) error { return nil }
}
