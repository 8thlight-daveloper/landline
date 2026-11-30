package main

import (
	"os"
	"regexp"
	"strconv"
	"syscall"

	"github.com/8thlight-daveloper/landline/internal/cli/command"
)

const (
	firstReadyNumber   = 3
	lastReadyNumber    = 999
	ignoredReadyReason = command.ReadyVariable + " is not an open pipe that the switchboard can write to, so it is ignored"
)

var readyNumberShape = regexp.MustCompile(`^[1-9][0-9]{0,2}$`)

type readyPipe struct{ file *os.File }

func takeReadyPipe() readyPipe {
	value, set := os.LookupEnv(command.ReadyVariable)
	os.Unsetenv(command.ReadyVariable)
	if !set {
		return readyPipe{}
	}
	descriptor, ok := writablePipeDescriptor(value)
	if !ok {
		say(ignoredReadyReason)
		return readyPipe{}
	}
	syscall.CloseOnExec(descriptor)
	return readyPipe{file: os.NewFile(uintptr(descriptor), "ready")}
}

func writablePipeDescriptor(value string) (int, bool) {
	if !readyNumberShape.MatchString(value) {
		return 0, false
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < firstReadyNumber || number > lastReadyNumber {
		return 0, false
	}
	var status syscall.Stat_t
	if syscall.Fstat(number, &status) != nil || status.Mode&syscall.S_IFMT != syscall.S_IFIFO {
		return 0, false
	}
	flags, err := fcntlGetFlags(number)
	if err != nil {
		return 0, false
	}
	if mode := flags & syscall.O_ACCMODE; mode != syscall.O_WRONLY && mode != syscall.O_RDWR {
		return 0, false
	}
	return number, true
}

func fcntlGetFlags(descriptor int) (int, error) {
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(descriptor), syscall.F_GETFL, 0)
	if errno != 0 {
		return 0, errno
	}
	return int(flags), nil
}

func (pipe readyPipe) announce() {
	if pipe.file == nil {
		return
	}
	pipe.file.Write([]byte{command.ReadyByte})
	pipe.file.Close()
}
