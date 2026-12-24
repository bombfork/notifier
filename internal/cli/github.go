package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/bombfork/notifier/internal/channel"
)

// inGitHubActions says whether the command runs in a workflow.
func inGitHubActions(env environment) bool {
	return env.getenv("GITHUB_ACTIONS") == "true"
}

// maskSecrets asks GitHub Actions to hide the secret settings from the logs.
// Values that come from secrets already are; this covers a credential kept in
// a variable or computed by a previous step.
func maskSecrets(out io.Writer, env environment, definitions []channel.Definition) error {
	if !inGitHubActions(env) {
		return nil
	}
	for _, definition := range definitions {
		for _, secret := range definition.Secrets(env.getenv) {
			// A workflow command is a single line.
			if strings.ContainsAny(secret, "\r\n") {
				continue
			}
			if _, err := fmt.Fprintf(out, "::add-mask::%s\n", secret); err != nil {
				return err
			}
		}
	}
	return nil
}

// outputDelimiter ends a value in GITHUB_OUTPUT. It only has to be absent
// from the values, which are channel names.
const outputDelimiter = "__NOTIFIER_OUTPUT_END__"

// writeStepOutputs appends the outputs of a send to the file GitHub Actions
// names in GITHUB_OUTPUT:
//
//   - sent: the channels that took the message, one per line.
func writeStepOutputs(env environment, sent []string) error {
	path := env.getenv("GITHUB_OUTPUT")
	if path == "" {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "sent<<%s\n", outputDelimiter)
	for _, name := range sent {
		b.WriteString(name + "\n")
	}
	b.WriteString(outputDelimiter + "\n")

	// #nosec G304 G703 -- the path is the file GitHub Actions gives the step.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("write step outputs: %w", err)
	}
	if _, err := f.WriteString(b.String()); err != nil {
		_ = f.Close()
		return fmt.Errorf("write step outputs: %w", err)
	}
	return f.Close()
}
