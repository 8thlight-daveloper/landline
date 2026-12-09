package main

import (
	"strings"
	"testing"
	"time"
)

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestNavigateTakesInstanceProjectAndIntervalAndSelectionTakesInstanceAndJSON(t *testing.T) {
	opts, problem := parseNavigator("navigate", []string{"--instance", "rex-1", "--project=team", "--interval", "750ms"}, env(nil))
	if problem != "" || opts.instance != "rex-1" || opts.project != "team" || opts.interval != 750*time.Millisecond {
		t.Errorf("%+v %q", opts, problem)
	}
	opts, problem = parseNavigator("selection", []string{"--json", "--instance=rex-1"}, env(nil))
	if problem != "" || !opts.asJSON || opts.instance != "rex-1" {
		t.Errorf("%+v %q", opts, problem)
	}
}

func TestTheFlagWinsTheVariableFillsAnEmptyOrAbsentFlagAndAnInvalidFlagDoesNotFallBack(t *testing.T) {
	variable := env(map[string]string{"LANDLINE_NAVIGATOR": "from-env"})
	for name, args := range map[string][]string{"absent": nil, "empty": {"--instance", ""}} {
		if opts, problem := parseNavigator("selection", args, variable); problem != "" || opts.instance != "from-env" {
			t.Errorf("%s: %+v %q", name, opts, problem)
		}
	}
	if opts, _ := parseNavigator("selection", []string{"--instance", "from-flag"}, variable); opts.instance != "from-flag" {
		t.Errorf("%+v", opts)
	}
	if _, problem := parseNavigator("selection", []string{"--instance", "a\tb"}, variable); !strings.Contains(problem, "usage:") {
		t.Errorf("an invalid flag fell back: %q", problem)
	}
	if _, problem := parseNavigator("selection", nil, env(nil)); !strings.Contains(problem, "usage:") {
		t.Errorf("no instance: %q", problem)
	}
}

func TestAFlagThatTheCommandDoesNotTakeAPositionalOrAMissingValueIsAUsageError(t *testing.T) {
	cases := map[string][]string{
		"json on navigate":      {"--json", "--instance", "a"},
		"project on selection":  {"--project", "p", "--instance", "a"},
		"interval on selection": {"--interval", "1s", "--instance", "a"},
		"positional":            {"extra", "--instance", "a"},
		"missing value":         {"--instance"},
		"unknown flag":          {"--bogus", "--instance", "a"},
	}
	for name, args := range cases {
		command := "selection"
		if name == "json on navigate" {
			command = "navigate"
		}
		if _, problem := parseNavigator(command, args, env(nil)); problem == "" {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, problem := parseNavigator("navigate", []string{"--instance", "a", "--interval", "soon"}, env(nil)); !strings.Contains(problem, badInterval) {
		t.Errorf("%q", problem)
	}
}

func TestTheServerNameIsTheHostAndPortOfTheAddress(t *testing.T) {
	if got := serverName("http://127.0.0.1:7777"); got != "127.0.0.1:7777" {
		t.Errorf("%s", got)
	}
	if got := serverName("not a url"); got != "not a url" {
		t.Errorf("%s", got)
	}
}
