package cli

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// action is the part of action.yml the settings of the channels appear in.
type action struct {
	Inputs map[string]struct {
		Description string `yaml:"description"`
		Required    bool   `yaml:"required"`
		Default     string `yaml:"default"`
	} `yaml:"inputs"`
	Runs struct {
		Steps []struct {
			ID  string            `yaml:"id"`
			Env map[string]string `yaml:"env"`
		} `yaml:"steps"`
	} `yaml:"runs"`
}

func readAction(t *testing.T) (action, map[string]string) {
	t.Helper()
	content, err := os.ReadFile("../../action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var a action
	if err := yaml.Unmarshal(content, &a); err != nil {
		t.Fatal(err)
	}
	for _, step := range a.Runs.Steps {
		if step.ID == "run" {
			return a, step.Env
		}
	}
	t.Fatal("action.yml has no step with the id run")
	return a, nil
}

// The action is the other way to give a setting: each one has an input,
// forwarded to the binary in the environment variable of the setting.
func TestActionForwardsEverySetting(t *testing.T) {
	a, env := readAction(t)

	settings := map[string]bool{}
	for _, definition := range Channels {
		for _, setting := range definition.Settings {
			settings[setting.Env] = true
			input, ok := a.Inputs[setting.Input()]
			if !ok {
				t.Errorf("action.yml has no input %s for %s", setting.Input(), setting.Env)
				continue
			}
			if !strings.HasPrefix(input.Description, definition.Name+": ") {
				t.Errorf("input %s: its description does not start with the channel, %q", setting.Input(), definition.Name+": ")
			}
			// The binary decides: the setting only matters when its channel
			// is asked for, and a default would hide a value that is not set.
			if input.Required || input.Default != "" {
				t.Errorf("input %s must be optional and without default", setting.Input())
			}
			if want := "${{ inputs." + setting.Input() + " }}"; env[setting.Env] != want {
				t.Errorf("the run step sets %s to %q, want %q", setting.Env, env[setting.Env], want)
			}
		}
	}

	for name := range env {
		if strings.HasPrefix(name, "NOTIFIER_") && !settings[name] {
			t.Errorf("the run step sets %s, which no channel reads", name)
		}
	}
}

func TestActionDocumentsEveryChannel(t *testing.T) {
	a, _ := readAction(t)
	for _, definition := range Channels {
		if !strings.Contains(a.Inputs["channels"].Description, "`"+definition.Name+"`") {
			t.Errorf("the channels input does not mention %s", definition.Name)
		}
	}
}
