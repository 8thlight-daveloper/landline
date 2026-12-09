//go:build !windows

package navigatorfiles

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

const (
	privateFolderMode = 0o700
	privateFileMode   = 0o600
	otherAccessBits   = 0o077
)

var (
	ErrUnsafe  = errors.New("unsafe")
	ErrRunning = errors.New("a navigator for this instance is already running")
)

func unsafe(path, reason string) error {
	return fmt.Errorf("%w: %s %s", ErrUnsafe, path, reason)
}

func ownerOf(info os.FileInfo) (uint32, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return stat.Uid, true
}

func CheckFolder(folder string, uid uint32) error {
	info, err := os.Lstat(folder)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return unsafe(folder, "is not a directory")
	}
	if owner, ok := ownerOf(info); !ok || owner != uid {
		return unsafe(folder, "is not owned by the current user")
	}
	if info.Mode().Perm() != privateFolderMode {
		return unsafe(folder, fmt.Sprintf("has mode %04o, not 0700", info.Mode().Perm()))
	}
	return nil
}

func CheckSocket(path string, uid uint32) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return unsafe(path, "is not a socket")
	}
	if owner, ok := ownerOf(info); !ok || owner != uid {
		return unsafe(path, "is not owned by the current user")
	}
	return nil
}

func checkLock(file *os.File, path string, uid uint32) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return unsafe(path, "is not a regular file")
	}
	if owner, ok := ownerOf(info); !ok || owner != uid {
		return unsafe(path, "is not owned by the current user")
	}
	if info.Mode().Perm()&otherAccessBits != 0 {
		return unsafe(path, fmt.Sprintf("has mode %04o, which gives group or other access", info.Mode().Perm()))
	}
	return nil
}
