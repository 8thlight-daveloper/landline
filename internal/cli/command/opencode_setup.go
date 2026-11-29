package command

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const opencodeHarness = "opencode"

const opencodeServerRemovalLine = "opencode has no command to remove an MCP server. Delete the landline entry under mcp.servers in ~/.config/opencode/opencode.json"

func runOpencodeRemove(print bool, env Env) int {
	if env.Home == "" {
		fmt.Fprintln(env.Stderr, "landline setup: there is no home folder to look for the skill in")
		return 1
	}
	if print {
		for _, path := range managedSkillFilesIn(skillFolderOf(opencodeHarness, env)) {
			fmt.Fprintln(env.Stdout, "delete", printableLine(path))
		}
		fmt.Fprintln(env.Stdout, opencodeServerRemovalLine)
		return 0
	}
	err := removeSkillFolder(opencodeHarness, env)
	fmt.Fprintln(env.Stdout, opencodeServerRemovalLine)
	if err != nil {
		fmt.Fprintln(env.Stderr, "landline setup: the skill was not removed:", err)
		return 1
	}
	return 0
}

func managedSkillFilesIn(dir string) []string {
	if _, linked := linkTarget(dir); linked {
		return nil
	}
	var files []string
	filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		relative, _ := filepath.Rel(dir, path)
		if content, err := os.ReadFile(path); err == nil && isManagedSkillFile(filepath.ToSlash(relative), content) {
			files = append(files, path)
		}
		return nil
	})
	return files
}
