//go:build !windows

package navigatorfiles

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/8thlight-daveloper/landline/tui/internal/instance"
	"github.com/8thlight-daveloper/landline/tui/internal/peeruser"
)

func homeWith(t *testing.T) (string, instance.Paths) {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "nf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	return home, instance.PathsFor(home, "rex-1")
}

func me() uint32 { return peeruser.Current() }

func TestTakeCreatesTheFolderChainPrivatelyAndBindsAPrivateSocketUnderAnOpenUmask(t *testing.T) {
	home, paths := homeWith(t)
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	claim, err := Take(home, paths, me())
	if err != nil {
		t.Fatal(err)
	}
	defer claim.Release()
	for _, path := range []string{filepath.Join(home, ".local"), filepath.Join(home, ".local/share"), filepath.Join(home, ".local/share/landline"), paths.Folder} {
		if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", path, info, err)
		}
	}
	if info, _ := os.Lstat(paths.Socket); info.Mode().Perm() != 0o600 || info.Mode()&os.ModeSocket == 0 {
		t.Errorf("socket %v", info.Mode())
	}
	if info, _ := os.Lstat(paths.Lock); info.Mode().Perm() != 0o600 {
		t.Errorf("lock %v", info.Mode())
	}
	if current := syscall.Umask(0); current != 0 {
		t.Errorf("the umask stayed %o after the bind", current)
	}
}

func TestAnExistingWritableParentIsNotCheckedOrChanged(t *testing.T) {
	home, paths := homeWith(t)
	share := filepath.Join(home, ".local", "share")
	if err := os.MkdirAll(share, 0o777); err != nil {
		t.Fatal(err)
	}
	os.Chmod(share, 0o777)
	claim, err := Take(home, paths, me())
	if err != nil {
		t.Fatal(err)
	}
	defer claim.Release()
	if info, _ := os.Lstat(share); info.Mode().Perm() != 0o777 {
		t.Errorf("%v", info.Mode())
	}
}

func TestAFolderOwnedByAnotherUserIsRefusedAndLeftWithNothingCreatedInIt(t *testing.T) {
	home, paths := homeWith(t)
	os.MkdirAll(paths.Folder, 0o700)
	_, err := Take(home, paths, me()+1)
	if !errors.Is(err, ErrUnsafe) {
		t.Fatalf("%v", err)
	}
	if entries, _ := os.ReadDir(paths.Folder); len(entries) != 0 {
		t.Errorf("created %v", entries)
	}
}

func TestAFolderThatIsASymlinkOrHasTheWrongModeIsRefused(t *testing.T) {
	home, paths := homeWith(t)
	os.MkdirAll(paths.Folder, 0o755)
	os.Chmod(paths.Folder, 0o755)
	if _, err := Take(home, paths, me()); !errors.Is(err, ErrUnsafe) {
		t.Errorf("mode 0755: %v", err)
	}
	if info, _ := os.Lstat(paths.Folder); info.Mode().Perm() != 0o755 {
		t.Errorf("the mode changed to %v", info.Mode().Perm())
	}
	os.Chmod(paths.Folder, 0o700)
	elsewhere := filepath.Join(home, "elsewhere")
	os.Rename(paths.Folder, elsewhere)
	os.Symlink(elsewhere, paths.Folder)
	if _, err := Take(home, paths, me()); !errors.Is(err, ErrUnsafe) {
		t.Errorf("symlink: %v", err)
	}
}

func TestALockFileOfAnotherOwnerASymlinkADirectoryOrWithGroupBitsIsRefusedAndLeftAlone(t *testing.T) {
	home, paths := homeWith(t)
	os.MkdirAll(paths.Folder, 0o700)
	os.WriteFile(paths.Lock, nil, 0o600)
	if _, err := Take(home, paths, me()+1); !errors.Is(err, ErrUnsafe) {
		t.Errorf("another owner: %v", err)
	}
	os.Chmod(paths.Lock, 0o660)
	if _, err := Take(home, paths, me()); !errors.Is(err, ErrUnsafe) {
		t.Errorf("group bits: %v", err)
	}
	if info, _ := os.Lstat(paths.Lock); info.Mode().Perm() != 0o660 {
		t.Errorf("the mode changed to %v", info.Mode().Perm())
	}
	os.Remove(paths.Lock)
	target := filepath.Join(home, "target")
	os.WriteFile(target, []byte("keep"), 0o600)
	os.Symlink(target, paths.Lock)
	if _, err := Take(home, paths, me()); !errors.Is(err, ErrUnsafe) {
		t.Errorf("symlink: %v", err)
	}
	if raw, _ := os.ReadFile(target); string(raw) != "keep" {
		t.Error("the target changed")
	}
	os.Remove(paths.Lock)
	os.Mkdir(paths.Lock, 0o700)
	if _, err := Take(home, paths, me()); !errors.Is(err, ErrUnsafe) {
		t.Errorf("directory: %v", err)
	}
}

func TestASocketPathHoldingAFileASymlinkOrAnotherOwnersSocketIsRefusedAndLeftUntouched(t *testing.T) {
	home, paths := homeWith(t)
	os.MkdirAll(paths.Folder, 0o700)
	os.WriteFile(paths.Socket, []byte("not a socket"), 0o600)
	if _, err := Take(home, paths, me()); !errors.Is(err, ErrUnsafe) {
		t.Errorf("regular file: %v", err)
	}
	if raw, _ := os.ReadFile(paths.Socket); string(raw) != "not a socket" {
		t.Error("the file changed")
	}
	os.Remove(paths.Socket)
	listener, _ := net.ListenUnix("unix", &net.UnixAddr{Name: paths.Socket, Net: "unix"})
	listener.SetUnlinkOnClose(false)
	listener.Close()
	before, _ := os.Lstat(paths.Socket)
	if _, err := Take(home, paths, me()+1); !errors.Is(err, ErrUnsafe) {
		t.Errorf("another owner: %v", err)
	}
	if after, err := os.Lstat(paths.Socket); err != nil || !os.SameFile(before, after) {
		t.Error("another owner's socket was removed")
	}
}

func TestAHeldLockRefusesASecondTakeAndLeavesTheStaleSocketUntilTheLockIsFree(t *testing.T) {
	home, paths := homeWith(t)
	first, err := Take(home, paths, me())
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.Lstat(paths.Socket)
	if _, err := Take(home, paths, me()); !errors.Is(err, ErrRunning) {
		t.Fatalf("%v", err)
	}
	if after, err := os.Lstat(paths.Socket); err != nil || !os.SameFile(before, after) {
		t.Error("a navigator that did not hold the lock touched the socket")
	}
	first.Release()
	second, err := Take(home, paths, me())
	if err != nil {
		t.Fatal(err)
	}
	second.Release()
}

func TestAStaleSocketOwnedByTheCurrentUserIsReplacedUnderTheLock(t *testing.T) {
	home, paths := homeWith(t)
	os.MkdirAll(paths.Folder, 0o700)
	listener, _ := net.ListenUnix("unix", &net.UnixAddr{Name: paths.Socket, Net: "unix"})
	listener.SetUnlinkOnClose(false)
	listener.Close()
	if conn, err := net.Dial("unix", paths.Socket); err == nil {
		conn.Close()
		t.Fatal("the socket accepted a connection before Take")
	}
	claim, err := Take(home, paths, me())
	if err != nil {
		t.Fatal(err)
	}
	defer claim.Release()
	conn, err := net.Dial("unix", paths.Socket)
	if err != nil {
		t.Fatalf("the stale socket stayed: %v", err)
	}
	conn.Close()
}

func TestReleaseRemovesOnlyItsOwnSocketKeepsTheLockFileAndFreesTheLock(t *testing.T) {
	home, paths := homeWith(t)
	claim, err := Take(home, paths, me())
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(paths.Socket+".other", []byte("other"), 0o600)
	os.Rename(paths.Socket+".other", paths.Socket)
	claim.Release()
	if raw, err := os.ReadFile(paths.Socket); err != nil || string(raw) != "other" {
		t.Errorf("release removed a file that is not its socket: %q %v", raw, err)
	}
	if _, err := os.Lstat(paths.Lock); err != nil {
		t.Error("the lock file was deleted")
	}
	again, err := Take(home, paths, me())
	if err == nil {
		again.Release()
		t.Fatal("a regular file at the socket path should have refused")
	}
	if errors.Is(err, ErrRunning) {
		t.Error("the lock is still held after release")
	}
	claim.Release()
}

func TestReleaseRemovesTheSocketItCreated(t *testing.T) {
	home, paths := homeWith(t)
	claim, err := Take(home, paths, me())
	if err != nil {
		t.Fatal(err)
	}
	claim.Release()
	if _, err := os.Lstat(paths.Socket); err == nil {
		t.Error("the socket stayed")
	}
}

func TestCheckFolderCheckSocketReportAMissingPathAsNotExist(t *testing.T) {
	_, paths := homeWith(t)
	if err := CheckFolder(paths.Folder, me()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%v", err)
	}
	if err := CheckSocket(paths.Socket, me()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%v", err)
	}
}

func TestAFailedIdentityReadClosesTheListenerRemovesTheSocketAndFreesTheLock(t *testing.T) {
	home, paths := homeWith(t)
	failure := errors.New("no identity")
	_, err := takeWith(home, paths, me(), func(string) (uint64, uint64, error) { return 0, 0, failure })
	if !errors.Is(err, failure) {
		t.Fatalf("%v", err)
	}
	if _, err := os.Lstat(paths.Socket); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the socket path is left behind: %v", err)
	}
	if _, err := os.Lstat(paths.Lock); err != nil {
		t.Errorf("the lock file is gone: %v", err)
	}
	claim, err := Take(home, paths, me())
	if err != nil {
		t.Fatalf("the next take: %v", err)
	}
	claim.Release()
}
