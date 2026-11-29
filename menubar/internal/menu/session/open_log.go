package session

import (
	"os"
	"path/filepath"

	"github.com/8thlight-daveloper/landline/menubar/internal/menu/model"
)

type LogOpener interface {
	Open(path string) error
}

func LogPath(home string) string {
	return filepath.Join(home, ".local", "share", "landline", "switchboard.out")
}

func LogExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (s *Session) OpenLog(opener LogOpener, path string) {
	if opener.Open(path) == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notice = model.OpenLogFailure
}
