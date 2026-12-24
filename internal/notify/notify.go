// Package notify sends one message to several channels: it selects them by
// name, validates all of them before any is used, and reports what each did.
package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bombfork/notifier/internal/channel"
)

// Target is a channel ready to send.
type Target struct {
	Name    string
	Channel channel.Channel
}

// Names reads channel names given in any mix of repeated values, commas,
// spaces and line breaks. Each name is returned once, in order.
func Names(values []string) []string {
	var names []string
	seen := map[string]bool{}
	for _, value := range values {
		fields := strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
		})
		for _, name := range fields {
			name = strings.ToLower(name)
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names
}

// Select returns the definitions of the named channels.
func Select(definitions []channel.Definition, names []string) ([]channel.Definition, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("no channel given: use one or more of %s", known(definitions))
	}
	var selected []channel.Definition
	var errs []error
	for _, name := range names {
		found := false
		for _, definition := range definitions {
			if definition.Name == name {
				selected = append(selected, definition)
				found = true
				break
			}
		}
		if !found {
			errs = append(errs, fmt.Errorf("unknown channel %q: use one or more of %s", name, known(definitions)))
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return selected, nil
}

func known(definitions []channel.Definition) string {
	names := make([]string, 0, len(definitions))
	for _, definition := range definitions {
		names = append(names, definition.Name)
	}
	return strings.Join(names, ", ")
}

// Open builds every channel from its settings, read with getenv. It fails
// when any of them is not usable, with the problems of all of them: nothing
// is sent to some channels when another one is known to be misconfigured.
func Open(definitions []channel.Definition, getenv func(string) string) ([]Target, error) {
	var targets []Target
	var errs []error
	for _, definition := range definitions {
		ch, err := definition.Open(getenv)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		targets = append(targets, Target{Name: definition.Name, Channel: ch})
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return targets, nil
}

// Send delivers the message to every target, also after one of them failed.
// It returns the names of the channels that took the message.
func Send(ctx context.Context, targets []Target, msg channel.Message) (sent []string, err error) {
	var errs []error
	for _, target := range targets {
		if err := target.Channel.Send(ctx, msg); err != nil {
			errs = append(errs, channel.Prefixed(target.Name, err))
			continue
		}
		sent = append(sent, target.Name)
	}
	return sent, errors.Join(errs...)
}
