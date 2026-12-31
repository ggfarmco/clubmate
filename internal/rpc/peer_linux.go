package rpc

import (
	"net"

	"clubmate/internal/paths"
)

func PeerPID(c net.Conn) int {
	uc, _ := c.(*net.UnixConn)
	pid, _ := paths.PeerCredentials(uc)
	return pid
}
