package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/8thlight-daveloper/landline/internal/cli/command"
	"github.com/8thlight-daveloper/landline/internal/log/store"
	"github.com/8thlight-daveloper/landline/internal/switchboard/server"
)

var (
	version = "dev"
	commit  = ""
	date    = ""
)

const name = "landline-switchboard"

const listeningLinePrefix = name + ": listening on "

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	hangUps := make(chan os.Signal, 1)
	signal.Notify(hangUps, syscall.SIGHUP)
	if len(args) == 1 && args[0] == "version" {
		fmt.Println(command.VersionLine(name, version, commit, date))
		return 0
	}
	ready := takeReadyPipe()
	home, _ := os.UserHomeDir()
	host, _ := os.Hostname()
	env := command.Env{
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		ConfigDir: filepath.Join(home, ".config", "landline"), Home: home, Host: host,
	}
	if _, err := os.Lstat(command.MachineKeyPath(env)); err == nil {
		say(command.MachineKeyPath(env) + " exists, so this home joined a switchboard and does not run one. Remove it and the machine line in config.toml before running a switchboard here")
		return 1
	}
	values, err := command.FlagValues(args, command.SwitchboardFlags...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s\nusage: %s [--addr A] [--log PATH] [--host H] [--keepalive D] [--delivery-timeout D] [--grace D] [--invite-lifetime D] [--signature-window D]\n       %s version\n", name, command.Printable(err.Error()), name, name)
		return 2
	}
	saved, err := command.ReadConfig(env)
	if err != nil {
		say(err)
		return 1
	}
	savedHost, savedPort, err := saved.Listen(os.Getenv)
	if err != nil {
		say(err)
		return 1
	}
	addr := command.Or(values["--addr"], net.JoinHostPort(savedHost, strconv.Itoa(savedPort)))
	if _, err := command.TimingFrom(values); err != nil {
		say(err)
		return 1
	}
	settings, flagLines, err := command.SwitchboardSettings(env, values)
	if err != nil {
		say(err)
		return 1
	}
	for _, line := range flagLines {
		say(line)
	}
	logPath, host, timing := settings.Log, settings.Host, settings.Timing
	warnIfExposed(addr)
	dataDirectory := filepath.Dir(command.DefaultLogPath(env))
	machinesPath := filepath.Join(dataDirectory, "machines.json")
	lockPath := command.SwitchboardLockPath(env)
	oldMachinesPath := filepath.Join(filepath.Dir(logPath), "machines.json")
	lock, err := server.LockDataDirectory(lockPath)
	if err != nil {
		say(err)
		return 1
	}
	defer lock.Release()
	if err := server.CheckLogIsItsOwnFile(logPath, machinesPath, lockPath, oldMachinesPath); err != nil {
		say(err)
		return 1
	}
	notice, err := server.CarryOverMachines(machinesPath, oldMachinesPath)
	if err != nil {
		say(err)
		return 1
	}
	if notice != "" {
		say(notice)
	}
	_, machinesErr := os.Lstat(machinesPath)
	machinesWereAbsent := errors.Is(machinesErr, os.ErrNotExist)
	log, err := store.Open(logPath)
	if err != nil {
		say(err)
		return 1
	}
	defer log.Close()
	if err := server.CheckLogIsItsOwnFile(logPath, machinesPath, lockPath); err != nil {
		log.Close()
		if machinesWereAbsent {
			os.Remove(machinesPath)
		}
		say(err)
		return 1
	}
	secret := os.Getenv("LANDLINE_SECRET")
	secretFromEnvironment := secret != ""
	if secret == "" {
		secret = saved.Secret
	}
	if secret == "" {
		say("there is no secret. Run landline server up, or set LANDLINE_SECRET")
		return 1
	}
	switchboard, err := server.New(server.Config{
		Secret: secret, Host: host,
		KeepaliveInterval: timing.Keepalive, DeliveryTimeout: timing.DeliveryTimeout, Grace: timing.Grace,
		InviteLifetime: timing.InviteLifetime, SignatureWindow: timing.SignatureWindow,
		MachinesPath: machinesPath,
		Refusals:     os.Stderr,
		Notify:       command.NotifyToStderr,
		Build:        server.BuildResponse{Version: version, Commit: commit, Date: date},
	}, log)
	if err != nil {
		say(err)
		return 1
	}
	listener, resolved, err := listenOn(addr)
	if err != nil {
		say(fmt.Sprintf("cannot listen on %s: %v", addr, err))
		return command.ExitCannotListen
	}
	switchboard.Listening()
	ready.announce()
	go reloadOnEveryHangUp(hangUps, switchboard, env, secretFromEnvironment)
	fmt.Fprint(os.Stderr, command.BannerFor(os.Stderr))
	fmt.Fprintln(os.Stderr, listeningLinePrefix+command.Printable(fmt.Sprintf("%s, host %q, log %s%s", listener.Addr(), host, logPath, asGiven(addr, listener.Addr().String(), resolved))))
	srv := &http.Server{Handler: switchboard.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second}
	if err := srv.Serve(listener); err != nil {
		say(err)
		return 1
	}
	return 0
}

func reloadOnEveryHangUp(hangUps <-chan os.Signal, switchboard *server.Server, env command.Env, secretFromEnvironment bool) {
	for range hangUps {
		say(reloadSecret(switchboard, env, secretFromEnvironment))
	}
}

func reloadSecret(switchboard *server.Server, env command.Env, secretFromEnvironment bool) string {
	if secretFromEnvironment {
		return "kept the secret in use, because it comes from LANDLINE_SECRET and not from config.toml"
	}
	saved, err := command.ReadConfig(env)
	if err != nil {
		return "kept the secret in use, because " + err.Error()
	}
	if saved.Secret == "" {
		return "kept the secret in use, because config.toml holds no secret"
	}
	changed, err := switchboard.ReplaceSecret(saved.Secret)
	switch {
	case err != nil:
		return "kept the secret in use, because the secret in config.toml cannot be used: " + err.Error()
	case changed:
		return "read the new secret from config.toml and ended every agent and observer token"
	}
	return "read config.toml again, and its secret is the one in use"
}

func say(text any) {
	fmt.Fprintln(os.Stderr, name+": "+command.Printable(fmt.Sprint(text)))
}

func listenOn(addr string) (net.Listener, []net.IP, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || net.ParseIP(host) != nil {
		listener, err := net.Listen("tcp", addr)
		return listener, nil, err
	}
	resolved, err := net.LookupIP(host)
	if err != nil {
		return nil, nil, err
	}
	if len(resolved) == 0 {
		return nil, nil, fmt.Errorf("lookup %s: no addresses", host)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(resolved[0].String(), port))
	return listener, resolved, err
}

func asGiven(addr, bound string, resolved []net.IP) string {
	if addr == bound {
		return ""
	}
	line := ", address as given " + addr
	if len(resolved) == 0 {
		return line
	}
	names := make([]string, len(resolved))
	for i, ip := range resolved {
		names[i] = ip.String()
	}
	return line + ", which resolves to " + strings.Join(names, ", ") + ". It bound " + bound
}

func warnIfExposed(addr string) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		say(fmt.Sprintf("warning: %s is not a loopback address. The switchboard speaks plain HTTP, so tokens and messages cross the network in the clear. Prefer localhost and a tunnel.", addr))
	}
}
