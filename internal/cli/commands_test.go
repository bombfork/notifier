package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bombfork/notifier/internal/channel"
)

// fake is a channel that records what it is sent, or fails.
type fake struct {
	err  error
	sent []channel.Message
}

func (f *fake) Send(_ context.Context, msg channel.Message) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, msg)
	return nil
}

// fakeDefinition is a channel that needs the secret NOTIFIER_<NAME>_TOKEN.
func fakeDefinition(name string, ch channel.Channel) channel.Definition {
	return channel.Definition{
		Name:     name,
		Summary:  "a fake channel",
		Settings: []channel.Setting{{Env: "NOTIFIER_" + strings.ToUpper(name) + "_TOKEN", Required: true, Secret: true}},
		New:      func(channel.Values) (channel.Channel, error) { return ch, nil },
	}
}

// harness runs commands against fake channels and a fake environment.
type harness struct {
	chat, pager *fake
	vars        map[string]string
	stdin       string
}

func newHarness() *harness {
	return &harness{
		chat:  &fake{},
		pager: &fake{},
		vars:  map[string]string{"NOTIFIER_CHAT_TOKEN": "chat-secret", "NOTIFIER_PAGER_TOKEN": "pager-secret"},
	}
}

func (h *harness) run(args ...string) (string, error) {
	root := newRootCommand(environment{
		getenv:   func(name string) string { return h.vars[name] },
		stdin:    strings.NewReader(h.stdin),
		channels: []channel.Definition{fakeDefinition("chat", h.chat), fakeDefinition("pager", h.pager)},
	})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestSend(t *testing.T) {
	h := newHarness()
	out, err := h.run("send", "--channel", "chat,pager",
		"--title", " Release published ", "--message", "v1.2.3 is out\n", "--status", "success",
		"--url", "https://example.com/release")
	if err != nil {
		t.Fatal(err)
	}
	if out != "chat: sent\npager: sent\n" {
		t.Errorf("output = %q", out)
	}
	want := channel.Message{
		Title:  "Release published",
		Body:   "v1.2.3 is out",
		Status: channel.StatusSuccess,
		URL:    "https://example.com/release",
	}
	for name, ch := range map[string]*fake{"chat": h.chat, "pager": h.pager} {
		if len(ch.sent) != 1 || ch.sent[0] != want {
			t.Errorf("%s got %+v, want %+v", name, ch.sent, want)
		}
	}
}

func TestSendChannelSelection(t *testing.T) {
	h := newHarness()
	if _, err := h.run("send", "--channel", "pager", "--message", "hello"); err != nil {
		t.Fatal(err)
	}
	if len(h.chat.sent) != 0 || len(h.pager.sent) != 1 {
		t.Errorf("chat got %d messages, pager %d", len(h.chat.sent), len(h.pager.sent))
	}

	// The form the action passes a multi-line input in.
	h = newHarness()
	if _, err := h.run("send", "--channel", "chat\npager\n", "--message", "hello"); err != nil {
		t.Fatal(err)
	}
	if len(h.chat.sent) != 1 || len(h.pager.sent) != 1 {
		t.Errorf("chat got %d messages, pager %d", len(h.chat.sent), len(h.pager.sent))
	}

	for args, want := range map[string]string{
		"":                    "no channel given: use one or more of chat, pager",
		"--channel= ":         "no channel given",
		"--channel=chat,fax":  `unknown channel "fax": use one or more of chat, pager`,
		"--channel=Chat,chat": "",
	} {
		h = newHarness()
		argv := []string{"send", "--message", "hello"}
		if args != "" {
			argv = append(argv, args)
		}
		_, err := h.run(argv...)
		switch {
		case want == "" && err != nil:
			t.Errorf("%q: %v", args, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: error %v does not contain %q", args, err, want)
		case want != "" && len(h.chat.sent) != 0:
			t.Errorf("%q: a message was sent", args)
		case want == "" && len(h.chat.sent) != 1:
			t.Errorf("%q: chat got %d messages, want 1", args, len(h.chat.sent))
		}
	}
}

func TestSendNothingWhenAChannelIsNotUsable(t *testing.T) {
	h := newHarness()
	h.vars["NOTIFIER_PAGER_TOKEN"] = ""
	_, err := h.run("send", "--channel", "chat,pager", "--message", "hello", "--status", "green")
	if err == nil {
		t.Fatal("no error")
	}
	// The problem of the message and the one of the settings, together.
	for _, want := range []string{
		`unknown status "green"`,
		"pager: NOTIFIER_PAGER_TOKEN is not set (action input pager-token)",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
	if len(h.chat.sent) != 0 {
		t.Error("chat got the message although pager cannot be used")
	}
}

func TestSendRejectsAnEmptyMessage(t *testing.T) {
	h := newHarness()
	_, err := h.run("send", "--channel", "chat", "--message", "  ", "--status", "failure")
	if err == nil || !strings.Contains(err.Error(), "the message is empty") {
		t.Errorf("error = %v", err)
	}
	if len(h.chat.sent) != 0 {
		t.Error("an empty message was sent")
	}
}

func TestSendGoesOnAfterAFailure(t *testing.T) {
	h := newHarness()
	h.chat.err = errors.New("the server answered 500")
	output := filepath.Join(t.TempDir(), "output")
	h.vars["GITHUB_OUTPUT"] = output

	out, err := h.run("send", "--channel", "chat,pager", "--message", "hello")
	if err == nil || err.Error() != "chat: the server answered 500" {
		t.Errorf("error = %v", err)
	}
	if out != "pager: sent\n" {
		t.Errorf("output = %q", out)
	}
	got, readErr := os.ReadFile(output)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if want := "sent<<" + outputDelimiter + "\npager\n" + outputDelimiter + "\n"; string(got) != want {
		t.Errorf("step outputs = %q, want %q", got, want)
	}
}

func TestSendStepOutputs(t *testing.T) {
	h := newHarness()
	output := filepath.Join(t.TempDir(), "output")
	if err := os.WriteFile(output, []byte("earlier=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.vars["GITHUB_OUTPUT"] = output

	if _, err := h.run("send", "--channel", "chat,pager", "--message", "hello"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	want := "earlier=1\nsent<<" + outputDelimiter + "\nchat\npager\n" + outputDelimiter + "\n"
	if string(got) != want {
		t.Errorf("step outputs = %q, want %q", got, want)
	}
}

func TestSendDryRun(t *testing.T) {
	h := newHarness()
	out, err := h.run("send", "--channel", "chat,pager", "--dry-run",
		"--title", "Done", "--message", "all good", "--status", "info", "--url", "https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	want := "dry run: nothing is sent\nchannels: chat, pager\ntitle: Done\nstatus: info\nurl: https://example.com\nmessage:\nall good\n"
	if out != want {
		t.Errorf("output:\n%s\nwant:\n%s", out, want)
	}
	if len(h.chat.sent)+len(h.pager.sent) != 0 {
		t.Error("a dry run sent the message")
	}

	h.vars["NOTIFIER_CHAT_TOKEN"] = ""
	if _, err := h.run("send", "--channel", "chat", "--dry-run", "--message", "hello"); err == nil {
		t.Error("a dry run does not check the settings")
	}
}

func TestSendMessageFile(t *testing.T) {
	h := newHarness()
	path := filepath.Join(t.TempDir(), "message.md")
	if err := os.WriteFile(path, []byte("from a file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.run("send", "--channel", "chat", "--message-file", path); err != nil {
		t.Fatal(err)
	}
	if len(h.chat.sent) != 1 || h.chat.sent[0].Body != "from a file" {
		t.Errorf("chat got %+v", h.chat.sent)
	}

	h = newHarness()
	h.stdin = "from the standard input\n"
	if _, err := h.run("send", "--channel", "chat", "--message-file", "-"); err != nil {
		t.Fatal(err)
	}
	if len(h.chat.sent) != 1 || h.chat.sent[0].Body != "from the standard input" {
		t.Errorf("chat got %+v", h.chat.sent)
	}

	h = newHarness()
	if _, err := h.run("send", "--channel", "chat", "--message-file", filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("no error for a file that does not exist")
	}
	if _, err := h.run("send", "--channel", "chat", "--message", "a", "--message-file", path); err == nil {
		t.Error("no error for --message with --message-file")
	}
}

func TestValidate(t *testing.T) {
	h := newHarness()
	out, err := h.run("validate", "--channel", "chat,pager")
	if err != nil {
		t.Fatal(err)
	}
	if out != "chat: settings are valid\npager: settings are valid\n" {
		t.Errorf("output = %q", out)
	}
	if len(h.chat.sent)+len(h.pager.sent) != 0 {
		t.Error("validate sent something")
	}

	h.vars["NOTIFIER_CHAT_TOKEN"] = ""
	h.vars["NOTIFIER_PAGER_TOKEN"] = ""
	_, err = h.run("validate", "--channel", "chat,pager")
	if err == nil {
		t.Fatal("no error")
	}
	want := "chat: NOTIFIER_CHAT_TOKEN is not set (action input chat-token)\n" +
		"pager: NOTIFIER_PAGER_TOKEN is not set (action input pager-token)"
	if err.Error() != want {
		t.Errorf("error:\n%s\nwant:\n%s", err, want)
	}

	// Only the channels asked for are checked.
	if _, err := newHarnessWithout("NOTIFIER_PAGER_TOKEN").run("validate", "--channel", "chat"); err != nil {
		t.Errorf("chat alone: %v", err)
	}
}

func newHarnessWithout(name string) *harness {
	h := newHarness()
	delete(h.vars, name)
	return h
}

func TestSecretsAreMaskedInGitHubActions(t *testing.T) {
	h := newHarness()
	out, err := h.run("validate", "--channel", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "::add-mask::") {
		t.Errorf("workflow command outside GitHub Actions: %q", out)
	}

	h.vars["GITHUB_ACTIONS"] = "true"
	for command, args := range map[string][]string{
		"validate": {"validate", "--channel", "chat"},
		"send":     {"send", "--channel", "chat", "--message", "hello"},
	} {
		out, err = h.run(args...)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out, "::add-mask::chat-secret\n") {
			t.Errorf("%s: output %q does not start by masking the secret", command, out)
		}
		if strings.Contains(out, "pager-secret") {
			t.Errorf("%s: the secret of a channel that is not used is printed: %q", command, out)
		}
	}
}

func TestChannelsListsEverySetting(t *testing.T) {
	root := NewRootCommand()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"channels"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, definition := range Channels {
		if !strings.Contains(out.String(), definition.Name+": "+definition.Summary) {
			t.Errorf("channel %s is not listed", definition.Name)
		}
		for _, setting := range definition.Settings {
			if !strings.Contains(out.String(), setting.Env) {
				t.Errorf("setting %s is not listed", setting.Env)
			}
		}
	}
	if !strings.Contains(out.String(), "optional, default 587") || !strings.Contains(out.String(), "required, secret") {
		t.Errorf("kinds are not shown:\n%s", out.String())
	}
}

func TestChannelDefinitions(t *testing.T) {
	names := map[string]bool{}
	envs := map[string]string{}
	for _, definition := range Channels {
		if names[definition.Name] {
			t.Errorf("channel %s is defined twice", definition.Name)
		}
		names[definition.Name] = true
		if definition.Name != strings.ToLower(definition.Name) {
			t.Errorf("channel %s: names are lower case, as the flag reads them", definition.Name)
		}
		for _, setting := range definition.Settings {
			if !strings.HasPrefix(setting.Env, "NOTIFIER_") {
				t.Errorf("%s does not start with NOTIFIER_", setting.Env)
			}
			if other, dup := envs[setting.Env]; dup {
				t.Errorf("%s is read by %s and %s", setting.Env, other, definition.Name)
			}
			envs[setting.Env] = definition.Name
			if setting.Description == "" {
				t.Errorf("%s has no description", setting.Env)
			}
			if setting.Required && setting.Default != "" {
				t.Errorf("%s is required and has a default", setting.Env)
			}
		}
	}
}
