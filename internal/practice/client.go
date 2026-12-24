package practice

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

var (
	errTimeout = errors.New("database query timed out")
	errFull    = errors.New("database is full")
	errLost    = errors.New("database connection lost")
)

// client sends queries over one shared connection and matches replies by id. A
// query that times out is forgotten here, but the database still works on it.
type client struct {
	addr string

	mu      sync.Mutex
	conn    net.Conn
	nextID  uint64
	waiting map[string]chan error
}

func newClient(addr string) *client {
	return &client{addr: addr, waiting: map[string]chan error{}}
}

func (c *client) query(timeout time.Duration) error {
	answer := make(chan error, 1)
	id, err := c.send(answer, timeout)
	if err != nil {
		return err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-answer:
		return err
	case <-timer.C:
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
		return errTimeout
	}
}

func (c *client) send(answer chan error, timeout time.Duration) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		conn, err := net.DialTimeout("tcp", c.addr, timeout)
		if err != nil {
			return "", err
		}
		c.conn = conn
		go c.read(conn)
	}
	c.nextID++
	id := fmt.Sprint(c.nextID)
	c.waiting[id] = answer
	c.conn.SetWriteDeadline(time.Now().Add(timeout))
	if _, err := fmt.Fprintf(c.conn, "%s\n", id); err != nil {
		delete(c.waiting, id)
		c.conn.Close()
		return "", err
	}
	return id, nil
}

func (c *client) read(conn net.Conn) {
	lines := bufio.NewScanner(conn)
	for lines.Scan() {
		status, id, _ := strings.Cut(lines.Text(), " ")
		c.mu.Lock()
		answer, ok := c.waiting[id]
		delete(c.waiting, id)
		c.mu.Unlock()
		if !ok {
			continue // the app gave up on this one
		}
		if status == "ok" {
			answer <- nil
		} else {
			answer <- errFull
		}
	}
	conn.Close()

	// Fail everything that was waiting, and let the next query reconnect.
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == conn {
		c.conn = nil
	}
	for id, answer := range c.waiting {
		answer <- errLost
		delete(c.waiting, id)
	}
}

func (c *client) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		c.conn.Close()
	}
}
