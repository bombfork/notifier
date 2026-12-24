package cli

import (
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/bombfork/notifier/internal/channel"
)

// Version is set at build time via -ldflags "-X github.com/bombfork/notifier/internal/cli.Version=...".
var Version = "0.1.0"

// environment is what the commands take from outside the process arguments.
type environment struct {
	// getenv reads the settings of the channels and the GitHub Actions
	// variables.
	getenv func(string) string
	// stdin is read for "--message-file -".
	stdin io.Reader
	// channels are the channels the commands know.
	channels []channel.Definition
}

func NewRootCommand() *cobra.Command {
	return newRootCommand(environment{getenv: os.Getenv, stdin: os.Stdin, channels: Channels})
}

func newRootCommand(env environment) *cobra.Command {
	root := &cobra.Command{
		Use:   "notifier",
		Short: "Send notifications from GitHub Actions workflow runs",
		Long: `Send notifications from GitHub Actions workflow runs.

A notification goes to one or more channels. Each channel reads its
credentials from environment variables and checks them before anything is
sent: "notifier channels" lists them.

bombfork notifier — https://github.com/bombfork/notifier`,
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("{{.Name}} version {{.Version}}\nThanks for using bombfork notifier — https://github.com/bombfork/notifier\n")

	root.AddCommand(newChannelsCommand(env), newValidateCommand(env), newSendCommand(env))

	return root
}
