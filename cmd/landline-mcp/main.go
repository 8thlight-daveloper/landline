package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/8thlight-daveloper/landline/internal/cli/command"
	client "github.com/8thlight-daveloper/landline/internal/client/http"
	mcp "github.com/8thlight-daveloper/landline/internal/mcp/server"
	"github.com/8thlight-daveloper/landline/internal/protocol/selector"
	"github.com/8thlight-daveloper/landline/internal/wake/codex"
	"github.com/8thlight-daveloper/landline/internal/wake/opencode"
)

var (
	version = "dev"
	commit  = ""
	date    = ""
)

const name = "landline-mcp"

func main() {
	os.Exit(run(os.Args[1:]))
}

func switchboardForgot(err error) bool {
	var refused *client.StatusError
	return errors.As(err, &refused) && refused.Status == http.StatusNotFound
}

func gitRunner(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

type process struct {
	args      []string
	in        io.Reader
	out       io.Writer
	errOut    io.Writer
	getenv    func(string) string
	configDir string
	home      string
	host      string
}

func run(args []string) int {
	home, _ := os.UserHomeDir()
	host, _ := os.Hostname()
	return process{
		args: args, in: os.Stdin, out: os.Stdout, errOut: os.Stderr, getenv: os.Getenv,
		configDir: filepath.Join(home, ".config", "landline"), home: home, host: host,
	}.run()
}

func (p process) env() command.Env {
	return command.Env{
		Stdin: p.in, Stdout: p.out, Stderr: p.errOut, Getenv: p.getenv,
		ConfigDir: p.configDir, Home: p.home, Host: p.host,
	}
}

func (p process) run() int {
	if len(p.args) == 1 && p.args[0] == "version" {
		fmt.Fprintln(p.out, command.VersionLine(name, version, commit, date))
		return 0
	}
	channel, as := false, ""
	var flagsSet []string
	overrides := command.Identity{LandlineVersion: version, LandlineCommit: commit, LandlineDate: date}
	targets := map[string]*string{
		"--as": &as, "--project": &overrides.Project, "--model": &overrides.Model, "--effort": &overrides.Effort,
		"--folder": &overrides.Folder, "--branch": &overrides.Branch,
	}
	for i := 0; i < len(p.args); i++ {
		if p.args[i] == "--channel" {
			channel = true
			flagsSet = append(flagsSet, "--channel")
			continue
		}
		target, known := targets[p.args[i]]
		if !known || i+1 >= len(p.args) {
			fmt.Fprintf(p.errOut, "%s: unknown or incomplete flag %s\n", name, p.args[i])
			return 2
		}
		*target = p.args[i+1]
		if p.args[i] != "--as" {
			flagsSet = append(flagsSet, p.args[i])
		}
		i++
	}
	if as == "" {
		as = p.getenv("LANDLINE_AS")
	}
	env := p.env()
	var direct *command.Direct
	if as != "" {
		c, err := command.Connect(as, env)
		if err != nil {
			fmt.Fprintln(p.errOut, name+":", err)
			return 1
		}
		direct = &c
	}
	front := selector.New(selector.Options{
		MCP:    p.mcpFrontEnd(channel, direct, overrides, opencodeSettings{ignored: append(append([]string{}, flagsSet...), p.ignoredVariables()...), asApplied: as != ""}),
		Bridge: p.bridgeFrontEnd(append(flagsSet, p.ignoredVariables()...), as != ""),
	})
	if err := front.Serve(p.in, p.out); err != nil {
		fmt.Fprintln(p.errOut, name+":", err)
		return 1
	}
	return 0
}

func (p process) mcpFrontEnd(channel bool, direct *command.Direct, overrides command.Identity, settings opencodeSettings) selector.FrontEnd {
	return func(in io.Reader, out io.Writer) error {
		clientVersion := &clientVersionSlot{}
		options := mcp.Options{
			Channel: channel, Waker: codex.New(), Notify: command.NotifyToStderr, Gone: switchboardForgot,
			OpenAgent: p.agentOpener(clientVersion), OpencodeWaker: opencode.New(), SessionGone: sessionGone,
			Ignored: settings.ignored, AsApplied: settings.asApplied,
		}
		if direct != nil {
			return mcp.ServeWith(in, out, *direct, options)
		}
		env := p.env()
		dir, _ := os.Getwd()
		session := command.NewSession(env, func() command.Identity { return command.DetectIdentity(env, dir, gitRunner) }, overrides)
		defer session.Close()
		options.OnClient = func(name, version string) {
			session.SetClient(name, version)
			clientVersion.set(name, version)
		}
		options.Project = session.Project
		options.ID = session.ID
		options.OnReady = func() {
			if _, err := session.Agents(); err != nil {
				command.NotifyToStderr(name + ": " + err.Error())
			}
		}
		return mcp.ServeWith(in, out, session, options)
	}
}
