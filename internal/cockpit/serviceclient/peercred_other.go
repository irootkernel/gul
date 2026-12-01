//go:build !darwin

package serviceclient

import (
	"errors"
	"net"
)

func VerifyPeerUID(net.Conn) error {
	return errors.New("unix peer UID verification unavailable on this platform")
}
