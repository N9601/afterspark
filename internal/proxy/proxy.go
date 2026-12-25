// Package proxy sits between an app and something it depends on, and can slow
// the replies down for a while. That slowdown is the shock.
package proxy

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/N9601/afterspark/internal/ports"
)

// Proxy forwards TCP connections to a target. It works with any protocol that
// runs over TCP, because it never looks inside the data.
type Proxy struct {
	ln     net.Listener
	target string

	replies atomic.Int64
	noPort  atomic.Bool

	mu      sync.Mutex
	delay   time.Duration
	changed chan struct{} // closed when delay changes
	closed  bool
	conns   map[net.Conn]bool
	wg      sync.WaitGroup
}

// Start listens on addr and forwards to target until Close.
func Start(addr, target string) (*Proxy, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	p := &Proxy{ln: ln, target: target, changed: make(chan struct{}), conns: map[net.Conn]bool{}}
	p.wg.Add(1)
	go p.accept()
	return p, nil
}

// Addr is the address the proxy is listening on.
func (p *Proxy) Addr() string { return p.ln.Addr().String() }

// Used reports whether the dependency has sent anything back through the proxy.
// If not, the app is probably still connected to the dependency directly.
func (p *Proxy) Used() bool { return p.replies.Load() > 0 }

// RanOutOfPorts reports whether, since the last call, a connection to the
// dependency failed because this computer had no port free.
func (p *Proxy) RanOutOfPorts() bool { return p.noPort.Swap(false) }

// Shock delays every reply by delay for the length of time given, then stops.
// Replies still being held when it stops are released at once, so the fault is
// really gone when Shock returns. It also stops early if ctx is cancelled.
func (p *Proxy) Shock(ctx context.Context, delay, length time.Duration) error {
	p.setDelay(delay)
	defer p.setDelay(0)
	timer := time.NewTimer(length)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops the proxy, drops its connections and waits for it to finish.
func (p *Proxy) Close() {
	p.mu.Lock()
	p.closed = true
	p.ln.Close()
	for c := range p.conns {
		c.Close()
	}
	p.mu.Unlock()
	p.setDelay(0) // wake anything holding a reply
	p.wg.Wait()
}

func (p *Proxy) setDelay(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.delay = d
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *Proxy) currentDelay() (time.Duration, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.delay, p.changed
}

// track remembers a connection so Close can drop it. It reports false, and
// closes the connection, if the proxy is already closed.
func (p *Proxy) track(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		c.Close()
		return false
	}
	p.conns[c] = true
	return true
}

func (p *Proxy) drop(c net.Conn) {
	c.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.conns, c)
}

func (p *Proxy) accept() {
	defer p.wg.Done()
	for {
		c, err := p.ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		p.wg.Add(1)
		go p.serve(c)
	}
}

func (p *Proxy) serve(app net.Conn) {
	defer p.wg.Done()
	if !p.track(app) {
		return
	}
	defer p.drop(app)
	dep, err := net.DialTimeout("tcp", p.target, 5*time.Second)
	if err != nil {
		if ports.RanOut(err) {
			p.noPort.Store(true)
		}
		return // closing the app's side is how a dead dependency looks
	}
	if !p.track(dep) {
		return
	}
	defer p.drop(dep)

	requests := make(chan struct{})
	go func() {
		defer close(requests)
		io.Copy(dep, app)
		closeWrite(dep)
	}()
	p.copyReplies(app, dep)
	// The dependency has finished talking, so nothing more can be answered.
	app.Close()
	dep.Close()
	<-requests
}

type chunk struct {
	at   time.Time
	data []byte
}

// copyReplies forwards data from the dependency to the app, holding each piece
// for the current delay. Pieces are read as they arrive and timed separately, so
// a delay makes replies late without also limiting how many get through.
func (p *Proxy) copyReplies(app, dep net.Conn) {
	// If this fills up, reading pauses and TCP slows the dependency down.
	held := make(chan chunk, 4096)
	go func() {
		defer close(held)
		buf := make([]byte, 32*1024)
		for {
			n, err := dep.Read(buf)
			if n > 0 {
				p.replies.Add(1)
				held <- chunk{time.Now(), append([]byte(nil), buf[:n]...)}
			}
			if err != nil {
				return
			}
		}
	}()
	for c := range held {
		p.hold(c.at)
		if _, err := app.Write(c.data); err != nil {
			dep.Close()
			for range held { // let the reader finish
			}
			return
		}
	}
}

// hold waits until the current delay has passed since at. The delay is looked up
// again whenever it changes.
func (p *Proxy) hold(at time.Time) {
	for {
		delay, changed := p.currentDelay()
		wait := time.Until(at.Add(delay))
		if delay == 0 || wait <= 0 {
			return
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-changed:
			timer.Stop()
		}
	}
}

func closeWrite(c net.Conn) {
	if t, ok := c.(*net.TCPConn); ok {
		t.CloseWrite()
	}
}
