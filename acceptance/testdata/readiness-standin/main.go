package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const readyVariable = "LANDLINE_READY_FD"

func main() {
	if os.Getenv("STANDIN_MODE") == "hold" {
		time.Sleep(2 * time.Minute)
		return
	}
	lock := takeLock()
	defer lock.Close()
	ready := readyDescriptor()
	writeObservation(ready)
	switch os.Getenv("STANDIN_MODE") {
	case "ready":
		time.Sleep(300 * time.Millisecond)
		ready.Write([]byte("1"))
		ready.Close()
		time.Sleep(time.Hour)
	case "ready-then-more-bytes":
		time.Sleep(300 * time.Millisecond)
		ready.Write([]byte("1"))
		ready.Write([]byte("x"))
		ready.Write([]byte("1"))
		time.Sleep(time.Hour)
	case "listening-line-only":
		fmt.Fprintln(os.Stderr, "landline-switchboard: listening on 127.0.0.1:1, host \"alpha-host\"")
		time.Sleep(time.Hour)
	case "exit3":
		fmt.Fprintln(os.Stderr, "landline-switchboard: cannot listen on alpha: address already in use")
		os.Exit(3)
	case "exit1":
		fmt.Fprintln(os.Stderr, "landline-switchboard: alpha could not start")
		os.Exit(1)
	case "close-then-exit":
		ready.Close()
		time.Sleep(time.Second)
		fmt.Fprintln(os.Stderr, "standin: still running after the descriptor closed")
		os.Exit(1)
	case "exit-with-child-holding":
		startHolder(ready)
		time.Sleep(300 * time.Millisecond)
		fmt.Fprintln(os.Stderr, "standin: exited while a child holds the descriptor")
		os.Exit(1)
	case "wrong-first-byte":
		ready.Write([]byte("2"))
		ready.Write([]byte("1"))
		time.Sleep(1500 * time.Millisecond)
		fmt.Fprintln(os.Stderr, "standin: exited after writing 2 and then 1")
		os.Exit(1)
	}
}

func takeLock() *os.File {
	dir := filepath.Join(os.Getenv("HOME"), ".local", "share", "landline")
	os.MkdirAll(dir, 0o700)
	lock, err := os.OpenFile(filepath.Join(dir, "switchboard.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil || syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		os.Exit(1)
	}
	lock.Truncate(0)
	lock.WriteString(strconv.Itoa(os.Getpid()))
	return lock
}

func readyDescriptor() *os.File {
	number, err := strconv.Atoi(os.Getenv(readyVariable))
	if err != nil || number < 0 {
		return nil
	}
	return os.NewFile(uintptr(number), "ready")
}

func writeObservation(ready *os.File) {
	path := os.Getenv("STANDIN_RECORD")
	if path == "" {
		return
	}
	entries := 0
	for _, pair := range os.Environ() {
		if strings.HasPrefix(pair, readyVariable+"=") {
			entries++
		}
	}
	lines := []string{
		"pid=" + strconv.Itoa(os.Getpid()),
		"entries=" + strconv.Itoa(entries),
		"value=" + os.Getenv(readyVariable),
	}
	if ready != nil {
		var info syscall.Stat_t
		if syscall.Fstat(int(ready.Fd()), &info) == nil {
			lines = append(lines, "pipe="+strconv.FormatBool(info.Mode&syscall.S_IFMT == syscall.S_IFIFO))
		}
	}
	os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

func startHolder(ready *os.File) {
	holder := exec.Command(os.Args[0])
	holder.Env = append(os.Environ(), "STANDIN_MODE=hold")
	holder.ExtraFiles = []*os.File{ready}
	if err := holder.Start(); err != nil {
		os.Exit(1)
	}
	os.WriteFile(os.Getenv("STANDIN_RECORD")+".holder", []byte(strconv.Itoa(holder.Process.Pid)), 0o600)
}
