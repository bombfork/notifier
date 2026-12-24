package notify

import (
	"context"
	"errors"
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

// definition is a channel that needs NOTIFIER_<NAME>_TOKEN.
func definition(name string, ch channel.Channel) channel.Definition {
	return channel.Definition{
		Name:     name,
		Settings: []channel.Setting{{Env: "NOTIFIER_" + strings.ToUpper(name) + "_TOKEN", Required: true}},
		New:      func(channel.Values) (channel.Channel, error) { return ch, nil },
	}
}

func TestNames(t *testing.T) {
	got := Names([]string{"discord, Email", "slack\n  discord\r\n", "", ","})
	if strings.Join(got, " ") != "discord email slack" {
		t.Errorf("names = %q", got)
	}
}

func TestSelect(t *testing.T) {
	definitions := []channel.Definition{definition("a", nil), definition("b", nil), definition("c", nil)}

	selected, err := Select(definitions, []string{"c", "a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(selected) != 2 || selected[0].Name != "c" || selected[1].Name != "a" {
		t.Errorf("selected = %v", selected)
	}

	_, err = Select(definitions, nil)
	if err == nil || !strings.Contains(err.Error(), "no channel given: use one or more of a, b, c") {
		t.Errorf("error = %v", err)
	}

	selected, err = Select(definitions, []string{"a", "x", "y"})
	if err == nil {
		t.Fatal("no error")
	}
	if selected != nil {
		t.Errorf("selected = %v, want nothing when a name is unknown", selected)
	}
	for _, want := range []string{`unknown channel "x"`, `unknown channel "y"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestOpen(t *testing.T) {
	a, b := &fake{}, &fake{}
	definitions := []channel.Definition{definition("a", a), definition("b", b)}

	targets, err := Open(definitions, func(string) string { return "token" })
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 || targets[0].Name != "a" || targets[0].Channel != a || targets[1].Channel != b {
		t.Errorf("targets = %v", targets)
	}
}

func TestOpenFailsAsAWhole(t *testing.T) {
	definitions := []channel.Definition{definition("a", &fake{}), definition("b", &fake{}), definition("c", &fake{})}

	targets, err := Open(definitions, func(name string) string {
		if name == "NOTIFIER_A_TOKEN" {
			return "token"
		}
		return ""
	})
	if err == nil {
		t.Fatal("no error")
	}
	if targets != nil {
		t.Errorf("targets = %v, want none when a channel is not usable", targets)
	}
	want := "b: NOTIFIER_B_TOKEN is not set (action input b-token)\nc: NOTIFIER_C_TOKEN is not set (action input c-token)"
	if err.Error() != want {
		t.Errorf("error:\n%s\nwant:\n%s", err, want)
	}
}

func TestSend(t *testing.T) {
	a, b, c := &fake{}, &fake{err: errors.New("the server answered 500")}, &fake{}
	targets := []Target{{"a", a}, {"b", b}, {"c", c}}
	msg := channel.Message{Title: "Done"}

	sent, err := Send(context.Background(), targets, msg)
	if strings.Join(sent, " ") != "a c" {
		t.Errorf("sent = %v, want a and c: a failure does not stop the others", sent)
	}
	if err == nil || err.Error() != "b: the server answered 500" {
		t.Errorf("error = %v", err)
	}
	if len(a.sent) != 1 || a.sent[0] != msg || len(c.sent) != 1 {
		t.Errorf("a got %v, c got %v", a.sent, c.sent)
	}
}
