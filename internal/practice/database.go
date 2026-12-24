// Package practice holds two small apps whose behaviour after a shock is known
// in advance. They are the answer key Afterspark is tested against.
//
// Both apps ask the same slow database one question per request. They differ in
// one thing: how they retry.
package practice

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// Database settings. One query at a time, 5 ms each, is 200 queries a second.
const (
	QueryTime  = 5 * time.Millisecond
	MaxBacklog = 2000
)

// Database is a pretend database that answers queries one at a time, in order.
//
// It has the flaw that makes a lasting outage possible: it cannot tell when the
// app has given up on a query, so it still spends time answering it.
//
// Each query is a line holding an id. The reply is "ok <id>", or "full <id>" if
// too many queries are already waiting.
type Database struct {
	ln    net.Listener
	queue chan query
	done  chan struct{}

	mu    sync.Mutex
	conns map[net.Conn]bool
	wg    sync.WaitGroup
}

type query struct {
	id      string
	conn    *replyConn
	arrived time.Time
}

// replyConn lets the worker and the reader write replies without mixing them.
type replyConn struct {
	mu sync.Mutex
	c  net.Conn
}

func (r *replyConn) reply(status, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.c.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := fmt.Fprintf(r.c, "%s %s\n", status, id); err != nil {
		r.c.Close()
	}
}

// StartDatabase listens on addr and serves until Close.
func StartDatabase(addr string) (*Database, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	d := &Database{
		ln:    ln,
		queue: make(chan query, MaxBacklog),
		done:  make(chan struct{}),
		conns: map[net.Conn]bool{},
	}
	d.wg.Add(2)
	go d.accept()
	go d.work()
	return d, nil
}

// Addr is the address the database is listening on.
func (d *Database) Addr() string { return d.ln.Addr().String() }

// Backlog is how many queries are waiting.
func (d *Database) Backlog() int { return len(d.queue) }

// Close stops the database and waits for it to finish.
func (d *Database) Close() {
	d.mu.Lock()
	select {
	case <-d.done:
		d.mu.Unlock()
		return
	default:
	}
	close(d.done)
	d.ln.Close()
	for c := range d.conns {
		c.Close()
	}
	d.mu.Unlock()
	d.wg.Wait()
}

func (d *Database) accept() {
	defer d.wg.Done()
	for {
		c, err := d.ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		d.mu.Lock()
		select {
		case <-d.done:
			d.mu.Unlock()
			c.Close()
			return
		default:
		}
		d.conns[c] = true
		d.wg.Add(1)
		d.mu.Unlock()
		go d.read(c)
	}
}

func (d *Database) read(c net.Conn) {
	defer d.wg.Done()
	defer func() {
		c.Close()
		d.mu.Lock()
		delete(d.conns, c)
		d.mu.Unlock()
	}()
	rc := &replyConn{c: c}
	lines := bufio.NewScanner(c)
	for lines.Scan() {
		q := query{id: lines.Text(), conn: rc, arrived: time.Now()}
		select {
		case d.queue <- q:
		default:
			rc.reply("full", q.id)
		}
	}
}

// work answers queries in order. Each one is planned to finish QueryTime after
// the one before it, or after it arrived if the database was idle. Planning from
// those times, not from when the worker woke up, means late timers on a busy
// computer do not lower the capacity, which would move the known tipping point.
func (d *Database) work() {
	defer d.wg.Done()
	var finish time.Time
	for {
		select {
		case <-d.done:
			return
		case q := <-d.queue:
			if finish.Before(q.arrived) {
				finish = q.arrived
			}
			finish = finish.Add(QueryTime)
			time.Sleep(time.Until(finish))
			q.conn.reply("ok", q.id)
		}
	}
}
