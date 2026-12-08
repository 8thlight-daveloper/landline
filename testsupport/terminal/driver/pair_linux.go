package driver

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const (
	setPseudoTerminalLock   = 0x40045431
	getPseudoTerminalNumber = 0x80045430
	setWindowSize           = 0x5414
)

func controlCall(file *os.File, request uintptr, argument unsafe.Pointer) error {
	raw, err := file.SyscallConn()
	if err != nil {
		return err
	}
	var failure error
	err = raw.Control(func(descriptor uintptr) {
		if _, _, code := syscall.Syscall(syscall.SYS_IOCTL, descriptor, request, uintptr(argument)); code != 0 {
			failure = code
		}
	})
	if err != nil {
		return err
	}
	return failure
}

func openPair() (*os.File, *os.File, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	var unlocked int32
	if err := controlCall(master, setPseudoTerminalLock, unsafe.Pointer(&unlocked)); err != nil {
		master.Close()
		return nil, nil, err
	}
	var number uint32
	if err := controlCall(master, getPseudoTerminalNumber, unsafe.Pointer(&number)); err != nil {
		master.Close()
		return nil, nil, err
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}

func resize(master *os.File, rows, columns uint16) error {
	size := windowSize{rows: rows, columns: columns}
	return controlCall(master, setWindowSize, unsafe.Pointer(&size))
}
