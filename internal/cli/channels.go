package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/bombfork/notifier/internal/channel"
	"github.com/bombfork/notifier/internal/channel/discord"
	"github.com/bombfork/notifier/internal/channel/email"
	"github.com/bombfork/notifier/internal/channel/slack"
	"github.com/bombfork/notifier/internal/notify"
)

// Channels are the channels notifier can send to. A new channel is added
// here, and its settings as inputs in action.yml.
var Channels = []channel.Definition{
	discord.Definition,
	email.Definition,
	slack.Definition,
}

// ChannelFlag is the name of the flag that selects the channels.
const ChannelFlag = "channel"

func addChannelFlag(cmd *cobra.Command) {
	cmd.Flags().StringArray(ChannelFlag, nil, "Channel to use; repeat the flag or separate the names with commas")
}

// selectedChannels are the definitions of the channels named by the flag.
func selectedChannels(cmd *cobra.Command, env environment) ([]channel.Definition, error) {
	values, err := cmd.Flags().GetStringArray(ChannelFlag)
	if err != nil {
		return nil, err
	}
	return notify.Select(env.channels, notify.Names(values))
}

func newChannelsCommand(env environment) *cobra.Command {
	return &cobra.Command{
		Use:   "channels",
		Short: "List the channels and the settings each one reads",
		Long: `List the channels and the settings each one reads.

Settings are environment variables. The composite action has one input per
setting, named after it: NOTIFIER_SMTP_HOST is the input smtp-host.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			for i, definition := range env.channels {
				if i > 0 {
					if _, err := fmt.Fprintln(out); err != nil {
						return err
					}
				}
				if _, err := fmt.Fprintf(out, "%s: %s\n", definition.Name, definition.Summary); err != nil {
					return err
				}
				table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
				for _, setting := range definition.Settings {
					if _, err := fmt.Fprintf(table, "  %s\t%s\t%s\n", setting.Env, settingKind(setting), setting.Description); err != nil {
						return err
					}
				}
				if err := table.Flush(); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// settingKind says whether a setting must be given and how it is treated.
func settingKind(setting channel.Setting) string {
	kind := []string{"optional"}
	if setting.Required {
		kind[0] = "required"
	}
	if setting.Secret {
		kind = append(kind, "secret")
	}
	if setting.Default != "" {
		kind = append(kind, "default "+setting.Default)
	}
	return strings.Join(kind, ", ")
}
