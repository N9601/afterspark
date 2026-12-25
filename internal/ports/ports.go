// Package ports recognises when this computer has run out of network ports.
//
// Every connection uses up a local port, and keeps it for a minute or more after
// closing. An app that retries a lot can use all of them. New connections then
// fail on this computer and never reach the dependency, which takes the load off
// it and can make a stuck app look as if it recovered.
package ports

import (
	"errors"
	"syscall"
)

// Advice says what to do about it.
const Advice = "this computer ran out of network ports, so the result cannot be trusted: wait two minutes, then use a lower load or shorter times, or run it on Linux"

// Windows socket errors that Go does not name on other systems.
const (
	wsaAddrInUse    = syscall.Errno(10048)
	wsaNoBufferLeft = syscall.Errno(10055)
)

// RanOut reports whether err, from opening a connection, means no port was free.
func RanOut(err error) bool {
	for _, e := range []error{syscall.EADDRNOTAVAIL, wsaAddrInUse, wsaNoBufferLeft} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
