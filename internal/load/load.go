// Package load sends steady traffic to an app and reports how each request went.
package load

import (
	"context"
	"errors"
	"time"
)

// ErrNotWritten is returned until Run is written.
var ErrNotWritten = errors.New("load.Run is not written yet")

// Config describes the traffic.
type Config struct {
	URL     string
	Rate    int           // requests a second
	Timeout time.Duration // how long to wait for each reply
}

// Result is how one request went.
type Result struct {
	Due  time.Time     // when it was meant to be sent
	Took time.Duration // from Due until the reply, or until it failed
	OK   bool          // true for a 2xx reply in time
}

// Run sends cfg.Rate requests a second to cfg.URL until ctx is cancelled. It
// then waits for the requests still in flight and returns nil.
//
// Requests go out on schedule even if earlier ones have not finished, because
// real users do not wait for each other. This is called open-loop traffic.
//
// Run calls report once for each request sent. It never calls it twice at the
// same time.
func Run(ctx context.Context, cfg Config, report func(Result)) error {
	// TODO: write this. The tests in load_test.go check it.
	return ErrNotWritten
}
