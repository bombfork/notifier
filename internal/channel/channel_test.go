package channel

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParseStatus(t *testing.T) {
	for input, want := range map[string]Status{
		"":          StatusNone,
		"  ":        StatusNone,
		"success":   StatusSuccess,
		"Failure":   StatusFailure,
		" WARNING ": StatusWarning,
		"cancelled": StatusCancelled,
		"info":      StatusInfo,
	} {
		got, err := ParseStatus(input)
		if err != nil {
			t.Errorf("ParseStatus(%q): %v", input, err)
		}
		if got != want {
			t.Errorf("ParseStatus(%q) = %q, want %q", input, got, want)
		}
	}

	_, err := ParseStatus("skipped")
	if err == nil {
		t.Fatal("ParseStatus(skipped): no error")
	}
	if !strings.Contains(err.Error(), "success, failure") {
		t.Errorf("error %q does not list the statuses", err)
	}
}

func TestStatusColor(t *testing.T) {
	if _, ok := StatusNone.Color(); ok {
		t.Error("no status has a color")
	}
	seen := map[int]Status{}
	for _, status := range statuses {
		rgb, ok := status.Color()
		if !ok {
			t.Errorf("%s has no color", status)
		}
		if other, dup := seen[rgb]; dup {
			t.Errorf("%s and %s share a color", status, other)
		}
		seen[rgb] = status
	}
}

func TestMessageValidate(t *testing.T) {
	valid := []Message{
		{Title: "t"},
		{Body: "b"},
		{Title: "t", Body: "b\nc", URL: "https://github.com/bombfork/notifier/actions/runs/1"},
	}
	for _, msg := range valid {
		if err := msg.Validate(); err != nil {
			t.Errorf("%+v: %v", msg, err)
		}
	}

	invalid := map[string]Message{
		"empty":              {},
		"the message is":     {Title: " ", Body: "\n"},
		"single line":        {Title: "a\nb"},
		"not an http":        {Body: "b", URL: "ftp://example.com"},
		"not an http or":     {Body: "b", URL: "example.com/path"},
		"not an http or htt": {Body: "b", URL: "https://"},
	}
	for want, msg := range invalid {
		err := msg.Validate()
		if err == nil {
			t.Errorf("%+v: no error", msg)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: error %q does not contain %q", msg, err, want)
		}
	}
}

func TestMessageValidateReportsEverything(t *testing.T) {
	err := Message{Title: "a\nb", URL: "nope"}.Validate()
	if err == nil {
		t.Fatal("no error")
	}
	if got := strings.Count(err.Error(), "\n") + 1; got != 2 {
		t.Errorf("%d problems reported, want 2: %v", got, err)
	}
}

func TestTruncate(t *testing.T) {
	for _, tc := range []struct {
		in    string
		limit int
		want  string
	}{
		{"hello", 10, "hello"},
		{"hello", 5, "hello"},
		{"hello", 4, "hel…"},
		{"héllo", 4, "hél…"},
		{"hello", 1, "…"},
		{"hello", 0, ""},
		{"hello", -3, ""},
	} {
		if got := Truncate(tc.in, tc.limit); got != tc.want {
			t.Errorf("Truncate(%q, %d) = %q, want %q", tc.in, tc.limit, got, tc.want)
		}
	}
}

func TestInputName(t *testing.T) {
	for env, want := range map[string]string{
		"NOTIFIER_SMTP_HOST":           "smtp-host",
		"NOTIFIER_DISCORD_WEBHOOK_URL": "discord-webhook-url",
	} {
		if got := InputName(env); got != want {
			t.Errorf("InputName(%q) = %q, want %q", env, got, want)
		}
	}
}

type nopChannel struct{ values Values }

func (nopChannel) Send(context.Context, Message) error { return nil }

func testDefinition(newErr error) Definition {
	return Definition{
		Name: "test",
		Settings: []Setting{
			{Env: "NOTIFIER_TEST_TOKEN", Required: true, Secret: true},
			{Env: "NOTIFIER_TEST_ROOM", Required: true},
			{Env: "NOTIFIER_TEST_PORT", Default: "25"},
			{Env: "NOTIFIER_TEST_PASSWORD", Secret: true},
		},
		New: func(values Values) (Channel, error) {
			if newErr != nil {
				return nil, newErr
			}
			return nopChannel{values: values}, nil
		},
	}
}

func getenv(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestDefinitionOpen(t *testing.T) {
	ch, err := testDefinition(nil).Open(getenv(map[string]string{
		"NOTIFIER_TEST_TOKEN": "  secret\n",
		"NOTIFIER_TEST_ROOM":  "general",
	}))
	if err != nil {
		t.Fatal(err)
	}
	values := ch.(nopChannel).values
	for env, want := range map[string]string{
		"NOTIFIER_TEST_TOKEN":    "secret",
		"NOTIFIER_TEST_ROOM":     "general",
		"NOTIFIER_TEST_PORT":     "25",
		"NOTIFIER_TEST_PASSWORD": "",
	} {
		if values[env] != want {
			t.Errorf("%s = %q, want %q", env, values[env], want)
		}
	}
}

func TestDefinitionOpenReportsEveryMissingSetting(t *testing.T) {
	// A secret that is not set reaches a workflow as an empty string, or as
	// blanks when it is written in a multi-line value.
	_, err := testDefinition(nil).Open(getenv(map[string]string{"NOTIFIER_TEST_TOKEN": "  "}))
	if err == nil {
		t.Fatal("no error")
	}
	want := "test: NOTIFIER_TEST_TOKEN is not set (action input test-token)\n" +
		"test: NOTIFIER_TEST_ROOM is not set (action input test-room)"
	if err.Error() != want {
		t.Errorf("error:\n%s\nwant:\n%s", err, want)
	}
}

func TestDefinitionOpenPrefixesTheErrorsOfNew(t *testing.T) {
	newErr := errors.Join(Invalid("NOTIFIER_TEST_ROOM", "is odd"), errors.New("other"))
	_, err := testDefinition(newErr).Open(getenv(map[string]string{
		"NOTIFIER_TEST_TOKEN": "secret",
		"NOTIFIER_TEST_ROOM":  "general",
	}))
	if err == nil {
		t.Fatal("no error")
	}
	want := "test: NOTIFIER_TEST_ROOM is odd (action input test-room)\ntest: other"
	if err.Error() != want {
		t.Errorf("error:\n%s\nwant:\n%s", err, want)
	}
	var settingErr *SettingError
	if !errors.As(err, &settingErr) || settingErr.Env != "NOTIFIER_TEST_ROOM" {
		t.Errorf("the setting error is not reachable through %v", err)
	}
}

func TestDefinitionSecrets(t *testing.T) {
	got := testDefinition(nil).Secrets(getenv(map[string]string{
		"NOTIFIER_TEST_TOKEN": " secret ",
		"NOTIFIER_TEST_ROOM":  "general",
	}))
	if len(got) != 1 || got[0] != "secret" {
		t.Errorf("secrets = %q, want [secret]", got)
	}
}
