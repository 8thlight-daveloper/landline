//go:build !windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/hubclient"
	"github.com/8thlight-daveloper/landline/tui/internal/instance"
	"github.com/8thlight-daveloper/landline/tui/internal/navigatorfiles"
	"github.com/8thlight-daveloper/landline/tui/internal/navigatorserver"
	"github.com/8thlight-daveloper/landline/tui/internal/pacing"
	"github.com/8thlight-daveloper/landline/tui/internal/peeruser"
	"github.com/8thlight-daveloper/landline/tui/internal/screen"
	"github.com/8thlight-daveloper/landline/tui/internal/selection"
	"github.com/8thlight-daveloper/landline/tui/internal/selectionquery"
	tea "github.com/charmbracelet/bubbletea"
)

func runNavigator(command string, args []string, stdout, stderr io.Writer) int {
	opts, problem := parseNavigator(command, args, os.Getenv)
	if opts.help {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	if problem != "" {
		return fail(stderr, problem, selectionquery.ExitUsage)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(stderr, "landline: "+err.Error(), 1)
	}
	paths := instance.PathsFor(home, opts.instance)
	if command == "selection" {
		return query(opts, paths, stdout, stderr)
	}
	return navigate(opts, home, paths, stdout, stderr)
}

func query(opts navigatorOptions, paths instance.Paths, stdout, stderr io.Writer) int {
	outcome := selectionquery.Run(selectionquery.Request{
		Instance: opts.instance, Paths: paths, SocketLimit: instance.SocketLimit(runtime.GOOS), JSON: opts.asJSON,
	}, selectionquery.RealEnvironment())
	fmt.Fprint(stdout, outcome.Stdout)
	if outcome.Reason != "" {
		return fail(stderr, outcome.Reason, outcome.Exit)
	}
	return outcome.Exit
}

func navigate(opts navigatorOptions, home string, paths instance.Paths, stdout, stderr io.Writer) int {
	if err := pacing.CheckInterval(opts.interval); err != nil {
		return fail(stderr, withUsage("landline: "+err.Error()), 2)
	}
	if !(isTerminal(os.Stdin) && isTerminal(stdout)) {
		return fail(stderr, usage, 2)
	}
	if err := instance.CheckSocketLength(paths.Socket, instance.SocketLimit(runtime.GOOS)); err != nil {
		return fail(stderr, "landline: "+err.Error(), 1)
	}
	quits := make(chan os.Signal, 1)
	signal.Notify(quits, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	defer func() {
		signal.Stop(quits)
		close(quits)
	}()
	claim, client, code := claimThenConnect(home, paths, func() (*hubclient.Client, int) { return connect(stderr) }, stderr)
	if claim == nil {
		return code
	}
	defer claim.Release()
	store := selection.NewStore(selection.NewTracker(opts.project))
	answer := func() []byte {
		raw, _ := json.Marshal(store.Tracker().Reply(opts.instance, serverName(client.Address()), time.Now()))
		return raw
	}
	go navigatorserver.Serve(claim.Listener(), navigatorserver.Defaults(answer))
	program := tea.NewProgram(screen.NewNavigator(client.Address(), opts.interval, client.Agents, time.Now, store), tea.WithAltScreen(), tea.WithoutSignalHandler())
	go func() {
		for range quits {
			program.Quit()
		}
	}()
	if _, err := program.Run(); err != nil && !errors.Is(err, tea.ErrProgramKilled) && !errors.Is(err, tea.ErrInterrupted) {
		return fail(stderr, "landline: "+err.Error(), 1)
	}
	return 0
}

func claimThenConnect(home string, paths instance.Paths, connectTo func() (*hubclient.Client, int), stderr io.Writer) (*navigatorfiles.Claim, *hubclient.Client, int) {
	claim, err := navigatorfiles.Take(home, paths, peeruser.Current())
	if err != nil {
		return nil, nil, fail(stderr, "landline: "+err.Error(), 1)
	}
	client, code := connectTo()
	if client == nil {
		claim.Release()
		return nil, nil, code
	}
	return claim, client, 0
}

func serverName(address string) string {
	if parsed, err := url.Parse(address); err == nil && parsed.Host != "" {
		return parsed.Host
	}
	return address
}
