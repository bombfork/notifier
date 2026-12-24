package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bombfork/notifier/internal/channel"
	"github.com/bombfork/notifier/internal/notify"
)

// stdinFile is the value of --message-file that reads the standard input.
const stdinFile = "-"

func newSendCommand(env environment) *cobra.Command {
	var (
		title, message, messageFile, status, url string
		dryRun                                   bool
		timeout                                  time.Duration
	)
	cmd := &cobra.Command{
		Use:   "send",
		Short: "Send a notification to one or more channels",
		Long: `Send a notification to one or more channels.

The settings of every channel given are checked first, as "notifier validate"
does: when one channel cannot be used, nothing is sent to the others. The
message then goes to each channel, also after one of them failed, and the
command fails when any did.

A message has a title, a body, or both. The status colors it where the channel
can; it takes the values of job.status in GitHub Actions. The url is what the
message is about, such as the workflow run.`,
		Example: `  NOTIFIER_DISCORD_WEBHOOK_URL=... notifier send --channel discord \
      --title "Release published" --status success --message "v1.2.3 is out"
  git log -1 | notifier send --channel email,slack --title "Deployed" --message-file -`,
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

			// Both are checked before failing, so that one run shows
			// everything there is to fix.
			msg, msgErr := buildMessage(env, title, message, messageFile, status, url)
			targets, openErr := notify.Open(definitions, env.getenv)
			if err := errors.Join(msgErr, openErr); err != nil {
				return err
			}

			if dryRun {
				return printDryRun(out, targets, msg)
			}

			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			sent, sendErr := notify.Send(ctx, targets, msg)
			for _, name := range sent {
				if _, err := fmt.Fprintf(out, "%s: sent\n", name); err != nil {
					return err
				}
			}
			return errors.Join(sendErr, writeStepOutputs(env, sent))
		},
	}
	addChannelFlag(cmd)
	cmd.Flags().StringVar(&title, "title", "", "Title of the message, a single line")
	cmd.Flags().StringVar(&message, "message", "", "Body of the message")
	cmd.Flags().StringVar(&messageFile, "message-file", "", `File to read the body of the message from, "-" for the standard input`)
	cmd.Flags().StringVar(&status, "status", "", "Status the message reports: success, failure, warning, cancelled or info")
	cmd.Flags().StringVar(&url, "url", "", "URL of what the message is about")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Check the settings and show the message without sending it")
	cmd.Flags().DurationVar(&timeout, "timeout", time.Minute, "Time allowed to send to all the channels")
	cmd.MarkFlagsMutuallyExclusive("message", "message-file")
	return cmd
}

// buildMessage assembles the message from the flags and validates it.
func buildMessage(env environment, title, body, file, status, url string) (channel.Message, error) {
	if file != "" {
		content, err := readMessageFile(env, file)
		if err != nil {
			return channel.Message{}, err
		}
		body = content
	}
	parsed, statusErr := channel.ParseStatus(status)
	msg := channel.Message{
		Title:  strings.TrimSpace(title),
		Body:   strings.TrimSpace(body),
		Status: parsed,
		URL:    strings.TrimSpace(url),
	}
	return msg, errors.Join(statusErr, msg.Validate())
}

func readMessageFile(env environment, path string) (string, error) {
	if path == stdinFile {
		content, err := io.ReadAll(env.stdin)
		if err != nil {
			return "", fmt.Errorf("read the message from the standard input: %w", err)
		}
		return string(content), nil
	}
	// #nosec G304 -- reading the file the caller names is the feature.
	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read the message: %w", err)
	}
	return string(content), nil
}

// printDryRun shows what a real run would send, and where.
func printDryRun(out io.Writer, targets []notify.Target, msg channel.Message) error {
	names := make([]string, 0, len(targets))
	for _, target := range targets {
		names = append(names, target.Name)
	}
	var b strings.Builder
	b.WriteString("dry run: nothing is sent\n")
	fmt.Fprintf(&b, "channels: %s\n", strings.Join(names, ", "))
	for _, field := range []struct{ name, value string }{
		{"title", msg.Title},
		{"status", string(msg.Status)},
		{"url", msg.URL},
	} {
		if field.value != "" {
			fmt.Fprintf(&b, "%s: %s\n", field.name, field.value)
		}
	}
	if msg.Body != "" {
		fmt.Fprintf(&b, "message:\n%s\n", msg.Body)
	}
	_, err := io.WriteString(out, b.String())
	return err
}
