package paths

import (
	"net"
	"os"

	"golang.org/x/sys/unix"
)

func VerifyPeer(c *net.UnixConn) error {
	_, err := PeerCredentials(c)
	return err
}

// PeerCredentials checks the uid and pid from the same kernel snapshot.
func PeerCredentials(c *net.UnixConn) (int, error) {
	if c == nil {
		return 0, ErrUntrustedPeer
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *unix.Ucred
	var readErr error
	if err = raw.Control(func(fd uintptr) { cred, readErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) }); err != nil {
		return 0, err
	}
	if readErr != nil {
		return 0, readErr
	}
	if cred == nil || cred.Pid <= 0 || int(cred.Uid) != os.Getuid() {
		return 0, ErrUntrustedPeer
	}
	return int(cred.Pid), nil
}
