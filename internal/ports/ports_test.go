package ports

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"syscall"
	"testing"
)

func TestRanOut(t *testing.T) {
	// The shape of a real error from an HTTP request.
	wrap := func(e error) error {
		return &url.Error{Op: "Get", Err: &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", e)}}
	}
	for _, e := range []error{syscall.EADDRNOTAVAIL, syscall.Errno(10048)} {
		if !RanOut(wrap(e)) {
			t.Errorf("%v was not recognised", e)
		}
	}
	for _, e := range []error{nil, errors.New("other"), wrap(syscall.ECONNREFUSED), fmt.Errorf("timeout")} {
		if RanOut(e) {
			t.Errorf("%v was taken for a lack of ports", e)
		}
	}
}
