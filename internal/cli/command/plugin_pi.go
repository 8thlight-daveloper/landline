package command

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed plugins/pi/landline.ts
var piPluginSource string

const (
	piPluginFile      = "landline.ts"
	piPluginFolder    = "extensions"
	piPathLinePrefix  = "const landlineMcpPath = "
	piManagedLinePart = "// managed by landline setup, build "
)

var piManagedLine = regexp.MustCompile(`^// managed by landline setup, build [^ \r\n]+(\r?\n|$)`)

func piAgentFolder(env Env) string {
	if folder := env.processEnvironment("PI_CODING_AGENT_DIR"); folder != "" {
		return folder
	}
	return filepath.Join(env.Home, ".pi", "agent")
}

func piPluginPath(env Env) string {
	return filepath.Join(piAgentFolder(env), piPluginFolder, piPluginFile)
}

func renderedPiPlugin(binary, version string) (string, error) {
	if version == "" {
		version = "dev"
	}
	quoted, err := quotedForTypeScript(binary)
	if err != nil {
		return "", err
	}
	lines := strings.Split(piPluginSource, "\n")
	replacedPath := false
	for i, line := range lines {
		switch {
		case i == 0:
			lines[i] = piManagedLinePart + version
		case strings.HasPrefix(line, piPathLinePrefix):
			lines[i] = piPathLinePrefix + quoted + ";"
			replacedPath = true
		}
	}
	if !replacedPath {
		return "", fmt.Errorf("the embedded pi plugin has no %q line", strings.TrimSpace(piPathLinePrefix))
	}
	return strings.Join(lines, "\n"), nil
}

func quotedForTypeScript(text string) (string, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		return "", err
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

func isManagedPiPlugin(content []byte) bool {
	return piManagedLine.Match(content)
}

func runSetupPi(remove, print bool, env Env) int {
	if env.Home == "" && env.processEnvironment("PI_CODING_AGENT_DIR") == "" {
		fmt.Fprintln(env.Stderr, "landline setup: there is no home folder to put the plugin in")
		return 1
	}
	path := piPluginPath(env)
	if remove {
		if print {
			fmt.Fprintln(env.Stdout, "rm", printableLine(path))
			return 0
		}
		if err := removePiPlugin(path, env); err != nil {
			fmt.Fprintln(env.Stderr, "landline setup: the plugin was not removed:", err)
			return 1
		}
		return 0
	}
	binary, err := findBinary(MCPBinaryName)
	if err != nil {
		fmt.Fprintln(env.Stderr, "landline setup:", err)
		return 1
	}
	if strings.Contains(binary, nixStoreMarker) {
		fmt.Fprintf(env.Stderr, "landline setup: warning: %s is at a Nix store path that garbage collection can remove. Install it with nix profile install and run setup again from there\n", MCPBinaryName)
	}
	content, err := renderedPiPlugin(binary, env.Version)
	if err != nil {
		fmt.Fprintln(env.Stderr, "landline setup:", err)
		return 1
	}
	if print {
		fmt.Fprint(env.Stdout, content)
		return 0
	}
	installed, err := installPiPlugin(path, content, env)
	if err != nil {
		fmt.Fprintln(env.Stderr, "landline setup: the plugin was not installed:", err)
		return 1
	}
	if installed {
		fmt.Fprintln(env.Stdout, "installed the landline plugin for pi at", printableLine(path))
	}
	return 0
}

func piLinkedAt(path string, env Env) bool {
	if target, linked := linkTarget(filepath.Dir(path)); linked {
		keptLink(env.Stdout, filepath.Dir(path), target)
		return true
	}
	if target, linked := linkTarget(path); linked {
		keptLink(env.Stdout, path, target)
		return true
	}
	return false
}

func installPiPlugin(path, content string, env Env) (bool, error) {
	if piLinkedAt(path, env) {
		return false, nil
	}
	if existing, err := os.ReadFile(path); err == nil {
		if !isManagedPiPlugin(existing) {
			fmt.Fprintf(env.Stdout, "kept %s, which is not managed by landline setup\n", printableLine(path))
			return false, nil
		}
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(path, []byte(content), 0o644)
}

func removePiPlugin(path string, env Env) error {
	if piLinkedAt(path, env) {
		return nil
	}
	existing, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !isManagedPiPlugin(existing) {
		fmt.Fprintf(env.Stdout, "kept %s\n", printableLine(path))
		return nil
	}
	return os.Remove(path)
}
