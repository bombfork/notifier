package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bombfork/notifier/internal/notify"
)

func newValidateCommand(env environment) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Check the settings of channels without sending anything",
		Long: `Check the settings of channels without sending anything.

Every setting of the channels given is read from the environment and checked:
required ones are set, each value has the form its channel expects. All the
problems are reported, and nothing is contacted.

Run it early in a job so that a missing secret fails the job at once, not when
the notification about the result is sent.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			definitions, err := selectedChannels(cmd, env)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if err := maskSecrets(out, env, definitions); err != nil {
				return err
			}
			targets, err := notify.Open(definitions, env.getenv)
			if err != nil {
				return err
			}
			for _, target := range targets {
				if _, err := fmt.Fprintf(out, "%s: settings are valid\n", target.Name); err != nil {
					return err
				}
			}
			return nil
		},
	}
	addChannelFlag(cmd)
	return cmd
}
