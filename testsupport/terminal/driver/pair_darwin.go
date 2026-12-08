package driver

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	grantPseudoTerminal  = 0x20007454
	unlockPseudoTerminal = 0x20007452
	namePseudoTerminal   = 0x40807453
	setWindowSize        = 0x80087467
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
	if err := controlCall(master, grantPseudoTerminal, nil); err != nil {
		master.Close()
		return nil, nil, err
	}
	if err := controlCall(master, unlockPseudoTerminal, nil); err != nil {
		master.Close()
		return nil, nil, err
	}
	var name [128]byte
	if err := controlCall(master, namePseudoTerminal, unsafe.Pointer(&name[0])); err != nil {
		master.Close()
		return nil, nil, err
	}
	length := 0
	for length < len(name) && name[length] != 0 {
		length++
	}
	slave, err := os.OpenFile(string(name[:length]), os.O_RDWR|syscall.O_NOCTTY, 0)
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
