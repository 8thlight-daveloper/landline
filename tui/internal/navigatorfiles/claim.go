//go:build !windows

package navigatorfiles

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/8thlight-daveloper/landline/tui/internal/instance"
)

const socketUmask = 0o177

type Claim struct {
	listener *net.UnixListener
	lock     *os.File
	socket   string
	device   uint64
	inode    uint64
	once     sync.Once
}

type identityReader func(path string) (device, inode uint64, err error)

func Take(home string, paths instance.Paths, uid uint32) (*Claim, error) {
	return takeWith(home, paths, uid, identityOf)
}

func takeWith(home string, paths instance.Paths, uid uint32, identify identityReader) (*Claim, error) {
	if err := createFolder(home, paths.Folder); err != nil {
		return nil, err
	}
	if err := CheckFolder(paths.Folder, uid); err != nil {
		return nil, err
	}
	lock, err := openLock(paths.Lock, uid)
	if err != nil {
		return nil, err
	}
	listener, err := bindOverStale(paths.Socket, uid)
	if err != nil {
		lock.Close()
		return nil, err
	}
	device, inode, err := identify(paths.Socket)
	if err != nil {
		listener.Close()
		os.Remove(paths.Socket)
		lock.Close()
		return nil, err
	}
	return &Claim{listener: listener, lock: lock, socket: paths.Socket, device: device, inode: inode}, nil
}

func (c *Claim) Listener() *net.UnixListener { return c.listener }

func (c *Claim) Release() {
	c.once.Do(func() {
		c.listener.Close()
		if device, inode, err := identityOf(c.socket); err == nil && device == c.device && inode == c.inode {
			os.Remove(c.socket)
		}
		c.lock.Close()
	})
}

func createFolder(home, folder string) error {
	relative, err := filepath.Rel(home, folder)
	if err != nil {
		return err
	}
	path := home
	for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
		path = filepath.Join(path, part)
		err := os.Mkdir(path, privateFolderMode)
		switch {
		case err == nil:
			if err := os.Chmod(path, privateFolderMode); err != nil {
				return err
			}
		case !errors.Is(err, os.ErrExist):
			return err
		}
	}
	return nil
}

func openLock(path string, uid uint32) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, privateFileMode)
	if err != nil {
		return nil, fmt.Errorf("%w: %s cannot be opened as the lock file: %v", ErrUnsafe, path, err)
	}
	if err := checkLock(file, path, uid); err != nil {
		file.Close()
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, err
	}
	return file, nil
}

func bindOverStale(path string, uid uint32) (*net.UnixListener, error) {
	switch err := CheckSocket(path, uid); {
	case err == nil:
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	previous := syscall.Umask(socketUmask)
	defer syscall.Umask(previous)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	listener.SetUnlinkOnClose(false)
	return listener, nil
}

func identityOf(path string) (device, inode uint64, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, 0, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, errors.New("no device and inode for " + path)
	}
	return uint64(stat.Dev), uint64(stat.Ino), nil
}
