package command

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type opencodeSetup struct {
	t       *testing.T
	home    string
	logFile string
	stdout  bytes.Buffer
	stderr  bytes.Buffer
}

func newOpencodeSetup(t *testing.T, opencodeScript string) *opencodeSetup {
	t.Helper()
	bin := t.TempDir()
	home := t.TempDir()
	setup := &opencodeSetup{t: t, home: home, logFile: filepath.Join(t.TempDir(), "calls.log")}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("landline-mcp", "exit 0\n")
	if opencodeScript != "" {
		write("opencode", "echo \"$@\" >> "+setup.logFile+"\n"+opencodeScript)
	}
	t.Setenv("PATH", bin)
	return setup
}

func (s *opencodeSetup) run(args ...string) int {
	s.t.Helper()
	s.stdout.Reset()
	s.stderr.Reset()
	env := Env{Stdout: &s.stdout, Stderr: &s.stderr, Home: s.home, Version: "9.9.9", Getenv: func(string) string { return "" }}
	return Run(append([]string{"setup"}, args...), env)
}

func (s *opencodeSetup) skillPath(parts ...string) string {
	return filepath.Join(append([]string{s.home, ".config", "opencode", "skills", "landline"}, parts...)...)
}

func (s *opencodeSetup) calls() string {
	data, _ := os.ReadFile(s.logFile)
	return string(data)
}

func TestSetupOpencodeAddsTheGlobalServerAndInstallsTheSkillInOpencodesFolder(t *testing.T) {
	setup := newOpencodeSetup(t, "exit 0\n")
	if status := setup.run("opencode"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, setup.stderr.String())
	}
	calls := setup.calls()
	want := "mcp add --global landline -- "
	if !strings.HasPrefix(calls, want) || !strings.HasSuffix(strings.TrimSpace(calls), "landline-mcp") || strings.Count(calls, "\n") != 1 {
		t.Fatalf("opencode ran %q, want one call starting %q and ending in landline-mcp", calls, want)
	}
	for _, name := range []string{"SKILL.md", "references/register.md", "references/agent.md"} {
		content, err := os.ReadFile(setup.skillPath(filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(string(content), "managed by landline setup, build 9.9.9") {
			t.Fatalf("%s has no managed line for this build", name)
		}
	}
}

func TestSetupOpencodeInstallsNoSkillWhenTheAddFails(t *testing.T) {
	setup := newOpencodeSetup(t, "exit 3\n")
	if status := setup.run("opencode"); status != 1 {
		t.Fatalf("status %d, want 1", status)
	}
	if _, err := os.Stat(setup.skillPath()); !os.IsNotExist(err) {
		t.Fatalf("a failed add installed the skill: %v", err)
	}
}

func TestSetupOpencodePrintShowsTheCommandAndChangesNothing(t *testing.T) {
	setup := newOpencodeSetup(t, "exit 0\n")
	if status := setup.run("opencode", "--print"); status != 0 {
		t.Fatalf("status %d", status)
	}
	if !strings.HasPrefix(setup.stdout.String(), "opencode mcp add --global landline -- ") {
		t.Fatalf("printed %q", setup.stdout.String())
	}
	if setup.calls() != "" {
		t.Fatalf("--print ran opencode: %q", setup.calls())
	}
	if _, err := os.Stat(setup.skillPath()); !os.IsNotExist(err) {
		t.Fatal("--print installed the skill")
	}
}

func TestSetupOpencodeKeepsAnUnmanagedSkillFileAndSymlinks(t *testing.T) {
	setup := newOpencodeSetup(t, "exit 0\n")
	if err := os.MkdirAll(setup.skillPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	own := setup.skillPath("SKILL.md")
	if err := os.WriteFile(own, []byte("my own skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if status := setup.run("opencode"); status != 0 {
		t.Fatalf("status %d", status)
	}
	if got, _ := os.ReadFile(own); string(got) != "my own skill\n" {
		t.Fatalf("an unmanaged SKILL.md was replaced: %q", got)
	}
	if !strings.Contains(setup.stdout.String(), "kept "+own+", which is not managed by landline setup") {
		t.Fatalf("stdout %q", setup.stdout.String())
	}
}

func TestSetupOpencodeNeverWritesThroughALinkedSkillFolder(t *testing.T) {
	setup := newOpencodeSetup(t, "exit 0\n")
	target := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(setup.skillPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, setup.skillPath()); err != nil {
		t.Fatal(err)
	}
	if status := setup.run("opencode"); status != 0 {
		t.Fatalf("status %d", status)
	}
	if entries, _ := os.ReadDir(target); len(entries) != 0 {
		t.Fatalf("setup wrote through the link: %v", entries)
	}
	if !strings.Contains(setup.stdout.String(), "a link to "+target+", which is yours") {
		t.Fatalf("stdout %q", setup.stdout.String())
	}
}

func TestSetupOpencodeRemoveDeletesManagedSkillFilesKeepsOthersAndPrintsTheMCPStep(t *testing.T) {
	setup := newOpencodeSetup(t, "exit 0\n")
	if status := setup.run("opencode"); status != 0 {
		t.Fatalf("install status %d", status)
	}
	extra := setup.skillPath("notes.txt")
	if err := os.WriteFile(extra, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := setup.calls()
	if status := setup.run("opencode", "--remove"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, setup.stderr.String())
	}
	if setup.calls() != before {
		t.Fatalf("--remove ran opencode: %q", setup.calls())
	}
	for _, name := range []string{"SKILL.md", "references"} {
		if _, err := os.Stat(setup.skillPath(name)); !os.IsNotExist(err) {
			t.Fatalf("%s survived --remove", name)
		}
	}
	if _, err := os.Stat(extra); err != nil {
		t.Fatalf("a file that is not managed was removed: %v", err)
	}
	if !strings.Contains(setup.stdout.String(), "kept "+extra) {
		t.Fatalf("stdout %q", setup.stdout.String())
	}
	line := "opencode has no command to remove an MCP server. Delete the landline entry under mcp.servers in ~/.config/opencode/opencode.json\n"
	if !strings.HasSuffix(setup.stdout.String(), line) {
		t.Fatalf("stdout %q does not end with the removal line", setup.stdout.String())
	}
}

func TestSetupOpencodeRemoveWithNoOpencodeOnThePathStillWorks(t *testing.T) {
	setup := newOpencodeSetup(t, "")
	if status := setup.run("opencode", "--remove"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, setup.stderr.String())
	}
	if !strings.Contains(setup.stdout.String(), "opencode has no command to remove an MCP server.") {
		t.Fatalf("stdout %q", setup.stdout.String())
	}
}

func TestSetupOpencodeRemoveExitsOneWhenASkillFileCannotBeRemoved(t *testing.T) {
	setup := newOpencodeSetup(t, "exit 0\n")
	if status := setup.run("opencode"); status != 0 {
		t.Fatalf("install status %d", status)
	}
	folder := setup.skillPath("references")
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(folder, 0o755) })
	if os.Geteuid() == 0 {
		t.Skip("root can remove files in a read-only folder")
	}
	if status := setup.run("opencode", "--remove"); status != 1 {
		t.Fatalf("status %d, want 1", status)
	}
	if !strings.Contains(setup.stdout.String(), "opencode has no command to remove an MCP server.") {
		t.Fatalf("the MCP step must print even when a file fails: %q", setup.stdout.String())
	}
}

func TestSetupOpencodeRemovePrintListsTheManagedFilesAndTheMCPStepAndChangesNothing(t *testing.T) {
	setup := newOpencodeSetup(t, "exit 0\n")
	if status := setup.run("opencode"); status != 0 {
		t.Fatalf("install status %d", status)
	}
	own := setup.skillPath("notes.txt")
	if err := os.WriteFile(own, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if status := setup.run("opencode", "--remove", "--print"); status != 0 {
		t.Fatalf("status %d", status)
	}
	out := setup.stdout.String()
	for _, name := range []string{"SKILL.md", filepath.Join("references", "register.md"), filepath.Join("references", "agent.md")} {
		if !strings.Contains(out, "delete "+setup.skillPath(name)) {
			t.Fatalf("stdout %q does not list %s", out, name)
		}
		if _, err := os.Stat(setup.skillPath(name)); err != nil {
			t.Fatalf("--print removed %s", name)
		}
	}
	if strings.Contains(out, own) {
		t.Fatalf("stdout lists a file that is not managed: %q", out)
	}
	if !strings.HasSuffix(out, "~/.config/opencode/opencode.json\n") {
		t.Fatalf("stdout %q", out)
	}
}

func TestTheSkillNamesOpencodeAndItsMentionAndReadsArgumentsFromTheMessage(t *testing.T) {
	for name, wants := range map[string][]string{
		"SKILL.md":               {"`@landline <subcommand>` in opencode", "words\nafter `@landline`", "never in a delivered message"},
		"references/register.md": {"@landline register [project]", "you need no Codex thread"},
		"references/agent.md":    {"@landline", "A delivered message has the marker as its first line"},
	} {
		content, err := renderedSkillFile(name, "x")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(content), want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
}
