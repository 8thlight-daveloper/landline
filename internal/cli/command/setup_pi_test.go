package command

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type piRig struct {
	home    string
	binary  string
	version string
	agent   string
}

func newPiRig(t *testing.T) *piRig {
	t.Helper()
	root := t.TempDir()
	binFolder := filepath.Join(root, "bin")
	if err := os.MkdirAll(binFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(binFolder, MCPBinaryName)
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binFolder)
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	return &piRig{home: home, binary: binary, version: "1.2.3"}
}

func (r *piRig) pluginPath() string {
	if r.agent != "" {
		return filepath.Join(r.agent, "extensions", "landline.ts")
	}
	return filepath.Join(r.home, ".pi", "agent", "extensions", "landline.ts")
}

func (r *piRig) setup(args ...string) run {
	var out run
	env := Env{
		Stdin: strings.NewReader(""), Stdout: &out.out, Stderr: &out.err, Home: r.home, Version: r.version,
		Getenv: func(key string) string {
			if key == "PI_CODING_AGENT_DIR" {
				return r.agent
			}
			return ""
		},
	}
	out.code = Run(append([]string{"setup", "pi"}, args...), env)
	return out
}

func (r *piRig) write(t *testing.T, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(r.pluginPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.pluginPath(), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *piRig) read(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(r.pluginPath())
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (r *piRig) exists() bool {
	_, err := os.Lstat(r.pluginPath())
	return err == nil
}

func differingLines(a, b string) []int {
	left, right := strings.Split(a, "\n"), strings.Split(b, "\n")
	if len(left) != len(right) {
		return []int{-1}
	}
	var lines []int
	for i := range left {
		if left[i] != right[i] {
			lines = append(lines, i)
		}
	}
	return lines
}

func TestSetupPiWritesTheEmbeddedPluginWithTheManagedLineAndThePathAsTheOnlyDifferences(t *testing.T) {
	rig := newPiRig(t)
	result := rig.setup()
	if result.code != 0 {
		t.Fatalf("%+v", result)
	}
	written := rig.read(t)
	if first := strings.SplitN(written, "\n", 2)[0]; first != "// managed by landline setup, build 1.2.3" {
		t.Errorf("first line %q", first)
	}
	if lines := differingLines(written, piPluginSource); len(lines) != 2 || lines[0] != 0 {
		t.Errorf("the plugin differs from the embedded source on lines %v, and may differ only on the managed line and the path line", lines)
	}
	want := "const landlineMcpPath = " + jsonQuoted(t, rig.binary) + ";"
	if !strings.Contains("\n"+written, "\n"+want+"\n") {
		t.Errorf("the path line %q is missing", want)
	}
	if !strings.Contains(result.out.String(), rig.pluginPath()) {
		t.Errorf("stdout does not name the file: %q", result.out.String())
	}
	info, err := os.Stat(rig.pluginPath())
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("mode %v, %v", info, err)
	}
}

func TestSetupPiInstallsNoSkill(t *testing.T) {
	rig := newPiRig(t)
	if result := rig.setup(); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	for _, folder := range []string{filepath.Join(rig.home, ".claude"), filepath.Join(rig.home, ".codex"), filepath.Join(rig.home, ".pi", "agent", "skills")} {
		if _, err := os.Stat(folder); err == nil {
			t.Errorf("setup pi made %s", folder)
		}
	}
}

func TestSetupPiWritesIntoThePiAgentFolderWhenItIsSet(t *testing.T) {
	rig := newPiRig(t)
	rig.agent = filepath.Join(t.TempDir(), "my-agent")
	if result := rig.setup(); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	if !rig.exists() {
		t.Error("the plugin is not under PI_CODING_AGENT_DIR")
	}
	if _, err := os.Stat(filepath.Join(rig.home, ".pi")); err == nil {
		t.Error("setup also wrote under the home folder")
	}
}

func TestSetupPiReplacesAManagedFileFromAnyBuild(t *testing.T) {
	for _, first := range []string{"// managed by landline setup, build 0.0.1", "// managed by landline setup, build abc1234", "// managed by landline setup, build dev"} {
		rig := newPiRig(t)
		rig.write(t, first+"\nexport default function () {}\n")
		result := rig.setup()
		if result.code != 0 {
			t.Fatalf("%q: %+v", first, result)
		}
		if got := strings.SplitN(rig.read(t), "\n", 2)[0]; got != "// managed by landline setup, build 1.2.3" {
			t.Errorf("%q: first line %q", first, got)
		}
		if strings.Contains(rig.read(t), "export default function () {}") {
			t.Errorf("%q: the old file stays", first)
		}
	}
}

func TestSetupPiKeepsAFileThatIsNotManaged(t *testing.T) {
	notManaged := []string{
		"export default function () {}\n",
		"\n// managed by landline setup, build 1.2.3\n",
		"//managed by landline setup, build 1.2.3\n",
		"// managed by landline setup, build \n",
		"// mine, managed by landline setup, build 1.2.3\n",
		"",
	}
	for _, content := range notManaged {
		rig := newPiRig(t)
		rig.write(t, content)
		result := rig.setup()
		if result.code != 0 {
			t.Fatalf("%q: %+v", content, result)
		}
		if got := rig.read(t); got != content {
			t.Errorf("%q: setup changed a file that is not managed to %q", content, got)
		}
		want := "kept " + rig.pluginPath() + ", which is not managed by landline setup\n"
		if !strings.Contains(result.out.String(), want) {
			t.Errorf("%q: stdout %q lacks %q", content, result.out.String(), want)
		}
	}
}

func TestSetupPiNeverWritesThroughALink(t *testing.T) {
	t.Run("the file is a link", func(t *testing.T) {
		rig := newPiRig(t)
		target := filepath.Join(t.TempDir(), "mine.ts")
		if err := os.WriteFile(target, []byte("// managed by landline setup, build 0.0.1\nmine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(rig.pluginPath()), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, rig.pluginPath()); err != nil {
			t.Fatal(err)
		}
		result := rig.setup()
		if result.code != 0 {
			t.Fatalf("%+v", result)
		}
		if raw, _ := os.ReadFile(target); string(raw) != "// managed by landline setup, build 0.0.1\nmine\n" {
			t.Errorf("setup wrote through the link: %q", raw)
		}
		want := "kept " + rig.pluginPath() + ", a link to " + target + ", which is yours\n"
		if !strings.Contains(result.out.String(), want) {
			t.Errorf("stdout %q lacks %q", result.out.String(), want)
		}
	})
	t.Run("the folder is a link", func(t *testing.T) {
		rig := newPiRig(t)
		target := t.TempDir()
		folder := filepath.Dir(rig.pluginPath())
		if err := os.MkdirAll(filepath.Dir(folder), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, folder); err != nil {
			t.Fatal(err)
		}
		result := rig.setup()
		if result.code != 0 {
			t.Fatalf("%+v", result)
		}
		if entries, _ := os.ReadDir(target); len(entries) != 0 {
			t.Errorf("setup wrote into the folder the link points at: %v", entries)
		}
		want := "kept " + folder + ", a link to " + target + ", which is yours\n"
		if !strings.Contains(result.out.String(), want) {
			t.Errorf("stdout %q lacks %q", result.out.String(), want)
		}
	})
}

func TestSetupPiCleansALinkTargetBeforePrintingIt(t *testing.T) {
	rig := newPiRig(t)
	if err := os.MkdirAll(filepath.Dir(rig.pluginPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/alpha-host/notes\x1b[2J\rkept nothing\nremoved everything", rig.pluginPath()); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"--remove"}} {
		result := rig.setup(args...)
		if strings.ContainsAny(result.out.String()+result.err.String(), "\x1b\r") || strings.Contains(result.out.String(), "\nremoved everything") {
			t.Errorf("%v: a control character from the link target reached the terminal: %q", args, result.out.String())
		}
	}
}

func TestSetupPiPrintShowsThePluginAndWritesNothing(t *testing.T) {
	rig := newPiRig(t)
	result := rig.setup("--print")
	if result.code != 0 {
		t.Fatalf("%+v", result)
	}
	if rig.exists() {
		t.Error("--print wrote the file")
	}
	if _, err := os.Stat(filepath.Join(rig.home, ".pi")); err == nil {
		t.Error("--print made a folder")
	}
	if !strings.HasPrefix(result.out.String(), "// managed by landline setup, build 1.2.3\n") || !strings.Contains(result.out.String(), jsonQuoted(t, rig.binary)) {
		t.Errorf("--print shows %q", result.out.String()[:80])
	}
}

func TestSetupPiPrintLeavesAnExistingFileAlone(t *testing.T) {
	rig := newPiRig(t)
	rig.write(t, "// managed by landline setup, build 0.0.1\nold\n")
	if result := rig.setup("--print"); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	if got := rig.read(t); got != "// managed by landline setup, build 0.0.1\nold\n" {
		t.Errorf("--print changed the file to %q", got)
	}
}

func TestSetupPiWarnsAboutANixStorePath(t *testing.T) {
	rig := newPiRig(t)
	store := filepath.Join(t.TempDir(), "nix", "store", "abc-landline")
	if err := os.MkdirAll(store, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(store, MCPBinaryName)
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", store)
	for _, args := range [][]string{nil, {"--print"}} {
		result := rig.setup(args...)
		want := "landline setup: warning: landline-mcp is at a Nix store path that garbage collection can remove. Install it with nix profile install and run setup again from there\n"
		if result.code != 0 || !strings.Contains(result.err.String(), want) {
			t.Errorf("%v: %+v", args, result)
		}
	}
	if !strings.Contains(rig.read(t), jsonQuoted(t, binary)) {
		t.Error("the plugin does not hold the Nix store path")
	}
}

func TestSetupPiWritesAPathThatIsAValidQuotedString(t *testing.T) {
	rig := newPiRig(t)
	hostile := filepath.Join(t.TempDir(), "a \"b\" \\c </script> $`x` d")
	if err := os.MkdirAll(hostile, 0o755); err != nil {
		t.Skip("this file system refuses the name")
	}
	binary := filepath.Join(hostile, MCPBinaryName)
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostile)
	if result := rig.setup(); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	var decoded string
	for _, line := range strings.Split(rig.read(t), "\n") {
		if rest, ok := strings.CutPrefix(line, "const landlineMcpPath = "); ok {
			if err := json.Unmarshal([]byte(strings.TrimSuffix(rest, ";")), &decoded); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
		}
	}
	if decoded != binary {
		t.Errorf("the plugin holds %q, want %q", decoded, binary)
	}
}

func TestSetupPiFailsWhenLandlineMcpIsNotInstalled(t *testing.T) {
	rig := newPiRig(t)
	t.Setenv("PATH", t.TempDir())
	if err := os.Remove(rig.binary); err != nil {
		t.Fatal(err)
	}
	result := rig.setup()
	if result.code != 1 || !strings.Contains(result.err.String(), "landline-mcp is not installed") {
		t.Errorf("%+v", result)
	}
	if rig.exists() {
		t.Error("setup wrote a plugin with no landline-mcp to start")
	}
}

func TestSetupPiRemoveDeletesAManagedFileAndOnlyThat(t *testing.T) {
	rig := newPiRig(t)
	if result := rig.setup(); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	neighbor := filepath.Join(filepath.Dir(rig.pluginPath()), "mine.ts")
	if err := os.WriteFile(neighbor, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := rig.setup("--remove")
	if result.code != 0 || rig.exists() {
		t.Fatalf("%+v exists %v", result, rig.exists())
	}
	if _, err := os.Stat(neighbor); err != nil {
		t.Errorf("setup --remove took a file that is not Landline's: %v", err)
	}
	if info, err := os.Stat(filepath.Dir(rig.pluginPath())); err != nil || !info.IsDir() {
		t.Errorf("setup --remove took pi's extensions folder: %v", err)
	}
}

func TestSetupPiRemoveKeepsAFileThatIsNotManaged(t *testing.T) {
	rig := newPiRig(t)
	rig.write(t, "export default function () {}\n")
	result := rig.setup("--remove")
	if result.code != 0 {
		t.Fatalf("%+v", result)
	}
	if got := rig.read(t); got != "export default function () {}\n" {
		t.Errorf("--remove changed the file: %q", got)
	}
	if want := "kept " + rig.pluginPath() + "\n"; result.out.String() != want {
		t.Errorf("stdout %q, want %q", result.out.String(), want)
	}
}

func TestSetupPiRemoveKeepsALinkAndSaysSo(t *testing.T) {
	rig := newPiRig(t)
	target := filepath.Join(t.TempDir(), "mine.ts")
	if err := os.WriteFile(target, []byte("// managed by landline setup, build 0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(rig.pluginPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, rig.pluginPath()); err != nil {
		t.Fatal(err)
	}
	result := rig.setup("--remove")
	if _, err := os.Stat(target); err != nil || result.code != 0 {
		t.Errorf("--remove took the link's target: %v %+v", err, result)
	}
	if want := "kept " + rig.pluginPath() + ", a link to " + target + ", which is yours\n"; result.out.String() != want {
		t.Errorf("stdout %q, want %q", result.out.String(), want)
	}
}

func TestSetupPiRemoveWithNothingInstalledSucceedsQuietly(t *testing.T) {
	rig := newPiRig(t)
	result := rig.setup("--remove")
	if result.code != 0 || result.out.Len() != 0 || result.err.Len() != 0 {
		t.Errorf("%+v", result)
	}
}

func TestSetupPiRemoveNeedsNoLandlineMcp(t *testing.T) {
	rig := newPiRig(t)
	if result := rig.setup(); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	t.Setenv("PATH", t.TempDir())
	if result := rig.setup("--remove"); result.code != 0 || rig.exists() {
		t.Errorf("%+v exists %v", result, rig.exists())
	}
}

func TestSetupPiRemovePrintNamesTheFileAndDeletesNothing(t *testing.T) {
	rig := newPiRig(t)
	if result := rig.setup(); result.code != 0 {
		t.Fatalf("%+v", result)
	}
	result := rig.setup("--remove", "--print")
	if want := "rm " + rig.pluginPath() + "\n"; result.code != 0 || result.out.String() != want {
		t.Errorf("%+v, want stdout %q", result, want)
	}
	if !rig.exists() {
		t.Error("--remove --print deleted the file")
	}
}

func TestSetupPiWithNoHomeFolderRefuses(t *testing.T) {
	rig := newPiRig(t)
	rig.home = ""
	result := rig.setup()
	if result.code != 1 || !strings.Contains(result.err.String(), "there is no home folder") {
		t.Errorf("%+v", result)
	}
}

func TestSetupRefusesAnUnknownHarnessAndNamesPi(t *testing.T) {
	rig := newPiRig(t)
	var out run
	env := Env{Stdin: strings.NewReader(""), Stdout: &out.out, Stderr: &out.err, Home: rig.home}
	out.code = Run([]string{"setup", "vim"}, env)
	if out.code != 2 || !strings.Contains(out.err.String(), `landline setup knows claude, codex, opencode, and pi, and not "vim"`) {
		t.Errorf("%+v", out)
	}
	out = run{}
	env.Stdout, env.Stderr = &out.out, &out.err
	out.code = Run([]string{"setup", "pi", "--bogus"}, env)
	if out.code != 2 || !strings.Contains(out.err.String(), "usage: landline setup claude|codex|opencode|pi [--remove] [--print]") {
		t.Errorf("%+v", out)
	}
}

func TestTheEmbeddedPiPluginHasTheTwoLinesSetupReplaces(t *testing.T) {
	lines := strings.Split(piPluginSource, "\n")
	if !piManagedLine.MatchString(lines[0] + "\n") {
		t.Errorf("first line %q is not a managed line", lines[0])
	}
	paths := 0
	for _, line := range lines {
		if strings.HasPrefix(line, "const landlineMcpPath = ") {
			paths++
		}
	}
	if paths != 1 {
		t.Errorf("%d path lines", paths)
	}
}

func jsonQuoted(t *testing.T, text string) string {
	t.Helper()
	quoted, err := quotedForTypeScript(text)
	if err != nil {
		t.Fatal(err)
	}
	return quoted
}
