package acceptance

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

const filesInstance = "rex-1"

func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode()
}

func namesIn(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

func sameFileAs(t *testing.T, before os.FileInfo, path string) bool {
	t.Helper()
	after, err := os.Lstat(path)
	return err == nil && os.SameFile(before, after)
}

func lstatOf(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func (n *navigatorWorld) expectRefusal(instance string) string {
	n.t.Helper()
	code, text := n.startRefusedNavigator(instance)
	if code != 1 || strings.TrimSpace(text) == "" {
		n.t.Fatalf("want exit 1 with a message, got exit %d: %q", code, text)
	}
	return text
}

func TestTheNavigatorCreatesTheFolderAndItsMissingParentsPrivatelyWithALockFileAndASocketNamedByTheHash(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	fresh := n.atHome(shortHome(t, 0))
	fresh.startNavigator(filesInstance)
	for _, step := range []string{".local", ".local/share", ".local/share/landline", navigatorFolderTail} {
		path := filepath.Join(fresh.home, step)
		if mode := modeOf(t, path); !mode.IsDir() || mode.Perm() != 0o700 {
			t.Errorf("%s is %v, not a directory with mode 0700", step, mode)
		}
	}
	folder := navigatorFolder(fresh.home)
	hash := instanceHash(filesInstance)
	if got := namesIn(t, folder); len(got) != 2 || got[0] != hash+".lock" || got[1] != hash+".sock" {
		t.Errorf("the folder holds %v, want %s.lock and %s.sock", got, hash, hash)
	}
	if mode := modeOf(t, lockOf(fresh.home, filesInstance)); !mode.IsRegular() || mode.Perm() != 0o600 {
		t.Errorf("the lock file is %v", mode)
	}
	if mode := modeOf(t, socketOf(fresh.home, filesInstance)); mode&os.ModeSocket == 0 || mode.Perm() != 0o600 {
		t.Errorf("the socket is %v", mode)
	}
}

func TestTheSocketAndTheLockAreStillPrivateWhenTheNavigatorStartsUnderAnOpenUmask(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	fresh := n.atHome(shortHome(t, 0))
	nav := fresh.startCommandWith(withoutNoColor(fresh.env), "/bin/sh", "-c", "umask 0; exec \"$0\" \"$@\"", fresh.bin,
		"navigate", "--instance", filesInstance, "--interval", navigatorInterval)
	nav.instance = filesInstance
	nav.waitListening()
	if mode := modeOf(t, socketOf(fresh.home, filesInstance)); mode.Perm() != 0o600 {
		t.Errorf("the socket is %v", mode)
	}
	if mode := modeOf(t, lockOf(fresh.home, filesInstance)); mode.Perm() != 0o600 {
		t.Errorf("the lock is %v", mode)
	}
	if mode := modeOf(t, navigatorFolder(fresh.home)); mode.Perm() != 0o700 {
		t.Errorf("the folder is %v", mode)
	}
}

func TestAnExistingParentThatOthersCanWriteIsNotCheckedAndNotChanged(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	home := shortHome(t, 0)
	if err := os.MkdirAll(filepath.Join(home, ".local", "share"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(home, ".local", "share"), 0o777); err != nil {
		t.Fatal(err)
	}
	n.atHome(home).startNavigator(filesInstance)
	if mode := modeOf(t, filepath.Join(home, ".local", "share")); mode.Perm() != 0o777 {
		t.Errorf("the parent is now %v", mode)
	}
	if mode := modeOf(t, navigatorFolder(home)); mode.Perm() != 0o700 {
		t.Errorf("the folder is %v", mode)
	}
}

func TestAnInstanceIdWithSeparatorsNeverReachesAFileNameAndTheReplyCarriesItExactly(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	instance := `../../X "Q" \ <A b>`
	n.registerClaims("team", "a1")
	n.startNavigator(instance, "a1")
	hash := instanceHash(instance)
	if got := namesIn(t, navigatorFolder(n.home)); len(got) != 2 || got[0] != hash+".lock" || got[1] != hash+".sock" {
		t.Errorf("the folder holds %v", got)
	}
	if reply := n.queryJSON(instance).reply; reply["instance"] != instance {
		t.Errorf("the reply names the instance %q", reply["instance"])
	}
	if _, err := os.Lstat(filepath.Join(n.home, ".local", "share", "landline", "X \"Q\" \\ <A b>.sock")); err == nil {
		t.Error("a file named after the instance exists")
	}
}

func TestAQuitKeyOrASighupSigintOrSigtermRemovesTheSocketAndKeepsTheLockFileSoTheNextNavigatorStartsClean(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1")
	stops := map[string]func(*navigator){
		"q":       func(nav *navigator) { nav.press("q") },
		"ctrl+c":  func(nav *navigator) { nav.press(keyControlC) },
		"SIGHUP":  func(nav *navigator) { nav.signal(syscall.SIGHUP) },
		"SIGINT":  func(nav *navigator) { nav.signal(syscall.SIGINT) },
		"SIGTERM": func(nav *navigator) { nav.signal(syscall.SIGTERM) },
	}
	var lock os.FileInfo
	for _, name := range []string{"q", "ctrl+c", "SIGHUP", "SIGINT", "SIGTERM"} {
		nav := n.startNavigator(filesInstance, "a1")
		if lock == nil {
			lock = lstatOf(t, lockOf(n.home, filesInstance))
		}
		stops[name](nav)
		nav.waitExit(10 * time.Second)
		if _, err := os.Lstat(socketOf(n.home, filesInstance)); err == nil {
			t.Errorf("%s: the socket is still there", name)
		}
		if !sameFileAs(t, lock, lockOf(n.home, filesInstance)) {
			t.Errorf("%s: the lock file was deleted or replaced", name)
		}
		if result := n.query(filesInstance); result.code != 5 {
			t.Errorf("%s: a query after the quit answers %+v", name, result)
		}
	}
}

func TestASigkillLeavesAStaleSocketThatAQueryAnswers5ForAndLeavesAndTheNextNavigatorForTheInstanceReplaces(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1")
	first := n.startNavigator(filesInstance, "a1")
	first.signal(syscall.SIGKILL)
	first.waitExit(10 * time.Second)
	stale := lstatOf(t, socketOf(n.home, filesInstance))
	if result := n.query(filesInstance, "--json"); result.code != 5 || result.stdout != "" || !oneLine(result.stderr) {
		t.Errorf("a query for the stale socket: %+v", result)
	}
	if !sameFileAs(t, stale, socketOf(n.home, filesInstance)) {
		t.Error("the query removed or replaced the stale socket")
	}
	second := n.startNavigator(filesInstance, "a1")
	if sameFileAs(t, stale, socketOf(n.home, filesInstance)) {
		t.Error("the stale socket is still in place after the new navigator started")
	}
	second.press("j")
	n.waitStatus(filesInstance, "selected", "a1")
}

func TestASecondNavigatorForTheSameInstanceRefusesWithExitOneAndTheFirstKeepsItsSocketAndItsSelection(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1", "b1")
	first := n.startNavigator(filesInstance, "a1")
	first.press("j")
	n.waitStatus(filesInstance, "selected", "a1")
	socket := lstatOf(t, socketOf(n.home, filesInstance))
	n.expectRefusal(filesInstance)

	if !sameFileAs(t, socket, socketOf(n.home, filesInstance)) {
		t.Error("the second navigator replaced the socket of the first")
	}
	n.expectSelection(filesInstance, "selected", "a1", 0)
	select {
	case <-first.exited:
		t.Error("the first navigator exited")
	default:
	}
}

func TestNavigatorsForTwoInstancesRunTogetherAndKeepTheirOwnSelections(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1", "b1")
	one := n.startNavigator("rex-1", "a1")
	n.startNavigator("rex-2", "a1")
	one.press("j", "j")
	n.waitStatus("rex-1", "selected", "b1")
	n.expectSelection("rex-2", "none", "", 3)
	if reply := n.queryJSON("rex-2").reply; reply["instance"] != "rex-2" {
		t.Errorf("rex-2 answered as %v", reply["instance"])
	}
}

func holdLock(t *testing.T, home, instance string) func() {
	t.Helper()
	prepareFolder(t, home)
	file, err := os.OpenFile(lockOf(home, instance), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	released := false
	release := func() {
		if !released {
			released = true
			file.Close()
		}
	}
	t.Cleanup(release)
	return release
}

func TestAHeldLockRefusesTheNavigatorAndLeavesAStaleSocketUntouchedUntilTheLockIsFree(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1")
	stale := leaveStaleSocket(t, n.home, filesInstance)
	release := holdLock(t, n.home, filesInstance)
	before := lstatOf(t, stale)
	n.expectRefusal(filesInstance)
	if !sameFileAs(t, before, stale) {
		t.Fatal("a navigator that did not hold the lock removed or replaced the socket")
	}
	release()
	n.startNavigator(filesInstance, "a1")
	if sameFileAs(t, before, stale) {
		t.Error("the navigator that holds the lock left the stale socket in place")
	}
	n.expectSelection(filesInstance, "none", "", 3)
}

func TestAFolderThatIsASymlinkOrHasTheWrongModeIsRefusedWithExitOneAndLeftAsItWas(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	folder := prepareFolder(t, n.home)
	if err := os.Chmod(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	n.expectRefusal(filesInstance)
	if mode := modeOf(t, folder); mode.Perm() != 0o755 {
		t.Errorf("the mode became %v", mode)
	}
	if got := namesIn(t, folder); len(got) != 0 {
		t.Errorf("the navigator created %v in an unsafe folder", got)
	}
	os.Chmod(folder, 0o700)
	elsewhere := filepath.Join(n.home, "elsewhere")
	os.Rename(folder, elsewhere)
	if err := os.Symlink(elsewhere, folder); err != nil {
		t.Fatal(err)
	}
	n.expectRefusal(filesInstance)
	if mode := modeOf(t, folder); mode&os.ModeSymlink == 0 {
		t.Errorf("the symlink became %v", mode)
	}
	if got := namesIn(t, elsewhere); len(got) != 0 {
		t.Errorf("the navigator created %v through the symlink", got)
	}
}

func TestALockFileThatIsASymlinkADirectoryOrReadableByOthersIsRefusedWithExitOneAndLeftAlone(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	folder := prepareFolder(t, n.home)
	lock := lockOf(n.home, filesInstance)
	target := filepath.Join(n.home, "target")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, lock); err != nil {
		t.Fatal(err)
	}
	n.expectRefusal(filesInstance)
	if raw, _ := os.ReadFile(target); string(raw) != "keep" || modeOf(t, lock)&os.ModeSymlink == 0 {
		t.Errorf("the symlink case changed %q %v", raw, modeOf(t, lock))
	}
	os.Remove(lock)
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	n.expectRefusal(filesInstance)
	if !modeOf(t, lock).IsDir() {
		t.Error("the directory case changed the path")
	}
	os.Remove(lock)
	for _, mode := range []os.FileMode{0o644, 0o660, 0o606} {
		if err := os.WriteFile(lock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(lock, mode); err != nil {
			t.Fatal(err)
		}
		n.expectRefusal(filesInstance)
		if got := modeOf(t, lock); got.Perm() != mode {
			t.Errorf("mode %v became %v", mode, got.Perm())
		}
		os.Remove(lock)
	}
	for _, name := range namesIn(t, folder) {
		if strings.HasSuffix(name, ".sock") {
			t.Errorf("a refused navigator left %s", name)
		}
	}
}

func TestARegularFileOrASymlinkAtTheSocketPathIsRefusedByTheNavigatorWithExitOneAndLeftUntouched(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	prepareFolder(t, n.home)
	socket := socketOf(n.home, filesInstance)
	if err := os.WriteFile(socket, []byte("not a socket"), 0o600); err != nil {
		t.Fatal(err)
	}
	n.expectRefusal(filesInstance)
	if raw, err := os.ReadFile(socket); err != nil || string(raw) != "not a socket" {
		t.Errorf("the file became %q %v", raw, err)
	}
	os.Remove(socket)
	target := filepath.Join(n.home, "target")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, socket); err != nil {
		t.Fatal(err)
	}
	n.expectRefusal(filesInstance)
	if raw, _ := os.ReadFile(target); string(raw) != "keep" || modeOf(t, socket)&os.ModeSymlink == 0 {
		t.Errorf("the symlink case changed %q %v", raw, modeOf(t, socket))
	}
}

func TestAnExitThatFindsAnotherFileAtTheSocketPathLeavesItAndStillReleasesTheLock(t *testing.T) {
	t.Parallel()
	n := startNavigatorWorld(t)
	n.registerClaims("team", "a1")
	for _, stop := range []string{"q", "SIGTERM"} {
		nav := n.startNavigator(filesInstance, "a1")
		path := socketOf(n.home, filesInstance)
		replacement := filepath.Join(navigatorFolder(n.home), "replacement")
		if err := os.WriteFile(replacement, []byte("not the navigator"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, path); err != nil {
			t.Fatal(err)
		}
		if stop == "q" {
			nav.press("q")
		} else {
			nav.signal(syscall.SIGTERM)
		}
		nav.waitExit(10 * time.Second)
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "not the navigator" {
			t.Errorf("%s: the exit removed or changed a file that is not its socket: %q %v", stop, raw, err)
		}
		lock, err := os.OpenFile(lockOf(n.home, filesInstance), os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Errorf("%s: the lock is still held after the exit: %v", stop, err)
		}
		lock.Close()
		os.Remove(path)
	}
}
