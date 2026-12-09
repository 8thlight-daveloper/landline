//go:build darwin

package peeruser

import "golang.org/x/sys/unix"

func peerOf(fd int) (uint32, error) {
	credential, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil {
		return 0, err
	}
	return credential.Uid, nil
}
