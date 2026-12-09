package main

import (
	"strings"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/instance"
	"github.com/8thlight-daveloper/landline/tui/internal/pacing"
)

type navigatorOptions struct {
	instance string
	project  string
	asJSON   bool
	help     bool
	interval time.Duration
}

func parseNavigator(command string, args []string, getenv func(string) string) (navigatorOptions, string) {
	opts := navigatorOptions{interval: pacing.DefaultInterval}
	var flagInstance string
	for i := 0; i < len(args); i++ {
		name, value, hasValue := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		if !strings.HasPrefix(args[i], "-") {
			return opts, usage
		}
		if name == "h" || name == "help" {
			opts.help = true
			return opts, ""
		}
		if name == "json" && command == "selection" {
			if hasValue {
				return opts, usage
			}
			opts.asJSON = true
			continue
		}
		if !takesValue(command, name) {
			return opts, usage
		}
		if !hasValue {
			if i+1 >= len(args) {
				return opts, usage
			}
			i++
			value = args[i]
		}
		switch name {
		case "instance":
			flagInstance = value
		case "project":
			opts.project = value
		case "interval":
			interval, err := time.ParseDuration(value)
			if err != nil {
				return opts, withUsage(badInterval)
			}
			opts.interval = interval
		}
	}
	id, err := instance.Resolve(flagInstance, getenv("LANDLINE_NAVIGATOR"))
	if err != nil {
		return opts, withUsage("landline: " + err.Error())
	}
	opts.instance = id
	return opts, ""
}

func takesValue(command, name string) bool {
	switch name {
	case "instance":
		return true
	case "project", "interval":
		return command == "navigate"
	}
	return false
}
