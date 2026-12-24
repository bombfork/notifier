// Package channel is the model shared by every notification channel: the
// message to deliver, the interface a channel implements, and the settings a
// channel reads its credentials from.
package channel

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Channel delivers a message to one destination.
type Channel interface {
	Send(ctx context.Context, msg Message) error
}

// Status says how the thing a message is about went. Channels render it the
// way they can: a color, a subject prefix.
type Status string

const (
	StatusNone      Status = ""
	StatusSuccess   Status = "success"
	StatusFailure   Status = "failure"
	StatusWarning   Status = "warning"
	StatusCancelled Status = "cancelled"
	StatusInfo      Status = "info"
)

// statuses are the values a message accepts. success, failure and cancelled
// are the values of job.status in GitHub Actions.
var statuses = []Status{StatusSuccess, StatusFailure, StatusWarning, StatusCancelled, StatusInfo}

// ParseStatus reads a status, case-insensitively. The empty string is
// StatusNone.
func ParseStatus(s string) (Status, error) {
	status := Status(strings.ToLower(strings.TrimSpace(s)))
	if status == StatusNone {
		return StatusNone, nil
	}
	names := make([]string, 0, len(statuses))
	for _, known := range statuses {
		if status == known {
			return status, nil
		}
		names = append(names, string(known))
	}
	return StatusNone, fmt.Errorf("unknown status %q: use one of %s", s, strings.Join(names, ", "))
}

// Color is the RGB color of a status. ok is false for StatusNone.
func (s Status) Color() (rgb int, ok bool) {
	switch s {
	case StatusSuccess:
		return 0x2ECC71, true
	case StatusFailure:
		return 0xE74C3C, true
	case StatusWarning:
		return 0xF1C40F, true
	case StatusCancelled:
		return 0x95A5A6, true
	case StatusInfo:
		return 0x3498DB, true
	}
	return 0, false
}

// Message is a notification, independent of the channel that delivers it.
type Message struct {
	// Title is a single line. Optional when there is a body.
	Title string
	// Body is free text. Optional when there is a title.
	Body   string
	Status Status
	// URL is what the message is about: a workflow run, a pull request.
	URL string
}

// Validate reports what makes a message impossible to deliver on any channel.
func (m Message) Validate() error {
	var errs []error
	if strings.TrimSpace(m.Title) == "" && strings.TrimSpace(m.Body) == "" {
		errs = append(errs, errors.New("the message is empty: give a title, a message, or both"))
	}
	if strings.ContainsAny(m.Title, "\r\n") {
		errs = append(errs, errors.New("the title must be a single line"))
	}
	if m.URL != "" {
		u, err := url.Parse(m.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("the url %q is not an http or https URL", m.URL))
		}
	}
	return errors.Join(errs...)
}

// Truncate cuts s to at most limit characters, ending with an ellipsis when
// something was cut.
func Truncate(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	if limit <= 0 {
		return ""
	}
	return string(runes[:limit-1]) + "…"
}

// envPrefix starts the name of every environment variable notifier reads.
const envPrefix = "NOTIFIER_"

// Setting is one value a channel reads from the environment: a credential or
// an option.
type Setting struct {
	// Env is the environment variable, starting with NOTIFIER_.
	Env         string
	Description string
	Required    bool
	// Secret settings are masked in the logs of GitHub Actions.
	Secret bool
	// Default is the value of an optional setting that is not set.
	Default string
}

// Input is the name of the action input that carries the setting.
func (s Setting) Input() string {
	return InputName(s.Env)
}

// InputName is the action input of an environment variable:
// NOTIFIER_SMTP_HOST is given by smtp-host.
func InputName(env string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(env, envPrefix), "_", "-"))
}

// SettingError is a problem with the value of one setting. It names the
// setting both ways it can be given and never holds the value.
type SettingError struct {
	Env     string
	Problem string
}

func (e *SettingError) Error() string {
	return fmt.Sprintf("%s %s (action input %s)", e.Env, e.Problem, InputName(e.Env))
}

// Invalid is the error of a setting whose value cannot be used. The problem
// completes "NOTIFIER_X ...": "is not an https URL".
func Invalid(env, problem string) error {
	return &SettingError{Env: env, Problem: problem}
}

// Values are the settings of a channel, by environment variable, trimmed and
// with defaults applied.
type Values map[string]string

// Definition describes a channel: its name, the settings it reads, and how to
// build it from them.
type Definition struct {
	// Name selects the channel on the command line.
	Name    string
	Summary string
	// Settings are every environment variable the channel reads.
	Settings []Setting
	// New validates the values and builds the channel. Required settings are
	// already known to be set.
	New func(values Values) (Channel, error)
}

// Open reads the settings of the channel with getenv, validates them, and
// builds the channel. It reports every problem found, not only the first.
func (d Definition) Open(getenv func(string) string) (Channel, error) {
	values := Values{}
	var errs []error
	for _, setting := range d.Settings {
		value := strings.TrimSpace(getenv(setting.Env))
		if value == "" {
			value = setting.Default
		}
		if value == "" && setting.Required {
			errs = append(errs, Invalid(setting.Env, "is not set"))
		}
		values[setting.Env] = value
	}
	if len(errs) == 0 {
		ch, err := d.New(values)
		if err == nil {
			return ch, nil
		}
		errs = append(errs, err)
	}
	return nil, Prefixed(d.Name, errors.Join(errs...))
}

// Secrets are the values of the secret settings that are set.
func (d Definition) Secrets(getenv func(string) string) []string {
	var secrets []string
	for _, setting := range d.Settings {
		if !setting.Secret {
			continue
		}
		if value := strings.TrimSpace(getenv(setting.Env)); value != "" {
			secrets = append(secrets, value)
		}
	}
	return secrets
}

// Prefixed puts the channel name in front of err, and in front of each error
// when err joins several, so that every line of the result names the channel.
func Prefixed(name string, err error) error {
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return fmt.Errorf("%s: %w", name, err)
	}
	var errs []error
	for _, e := range joined.Unwrap() {
		errs = append(errs, Prefixed(name, e))
	}
	return errors.Join(errs...)
}
