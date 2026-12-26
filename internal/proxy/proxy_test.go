package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// echo starts a server that sends back whatever it gets.
func echo(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				io.Copy(c, c)
			}()
		}
	}()
	return ln.Addr().String()
}

func open(t *testing.T) (*Proxy, net.Conn) {
	t.Helper()
	p, err := Start("127.0.0.1:0", echo(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	c, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(20 * time.Second))
	return p, c
}

func roundTrip(t *testing.T, c net.Conn, r *bufio.Reader) time.Duration {
	t.Helper()
	start := time.Now()
	fmt.Fprintln(c, "hello")
	if line, err := r.ReadString('\n'); err != nil || line != "hello\n" {
		t.Fatalf("got %q, %v", line, err)
	}
	return time.Since(start)
}

func TestDataArrivesUnchanged(t *testing.T) {
	_, c := open(t)
	sent := make([]byte, 8<<20)
	rand.Read(sent)
	go func() {
		c.Write(sent)
		c.(*net.TCPConn).CloseWrite()
	}()
	got, err := io.ReadAll(c)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, sent) {
		t.Fatalf("got %d bytes that do not match the %d sent", len(got), len(sent))
	}
}

func TestShockSlowsRepliesThenStops(t *testing.T) {
	p, c := open(t)
	r := bufio.NewReader(c)
	if p.Used() {
		t.Error("Used is true before anything was sent")
	}
	if d := roundTrip(t, c, r); d > 200*time.Millisecond {
		t.Fatalf("took %v before the shock", d)
	}
	if !p.Used() {
		t.Error("Used is false after a reply")
	}
	done := make(chan error, 1)
	go func() { done <- p.Shock(context.Background(), 300*time.Millisecond, time.Second) }()
	time.Sleep(50 * time.Millisecond)
	if d := roundTrip(t, c, r); d < 300*time.Millisecond {
		t.Fatalf("took %v during the shock, want at least 300ms", d)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if d := roundTrip(t, c, r); d > 200*time.Millisecond {
		t.Fatalf("took %v after the shock", d)
	}
}

// A delay must make replies late, not limit how many get through. A proxy that
// slept after each read would need 50 x 300ms here.
func TestDelayIsNotAThrottle(t *testing.T) {
	p, c := open(t)
	p.setDelay(300 * time.Millisecond)
	start := time.Now()
	go func() {
		for range 50 {
			fmt.Fprintln(c, "hello")
			time.Sleep(5 * time.Millisecond)
		}
	}()
	r := bufio.NewReader(c)
	for range 50 {
		if _, err := r.ReadString('\n'); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("50 replies took %v", d)
	}
}

func TestHeldRepliesAreReleasedWhenShockEnds(t *testing.T) {
	p, c := open(t)
	go p.Shock(context.Background(), time.Hour, 300*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	if d := roundTrip(t, c, bufio.NewReader(c)); d > 5*time.Second {
		t.Fatalf("reply was held for %v after the shock ended", d)
	}
}

func TestDeadDependencyClosesConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	ln.Close()
	p, err := Start("127.0.0.1:0", dead)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	c, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("connection stayed open")
	}
}

func TestOutageRefusesConnectionsThenEnds(t *testing.T) {
	p, c := open(t)
	roundTrip(t, c, bufio.NewReader(c))
	done := make(chan error, 1)
	go func() { done <- p.Outage(context.Background(), 4*time.Second) }()

	c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("an open connection should break at once, got %v", err)
	}
	if n, err := net.DialTimeout("tcp", p.Addr(), 3*time.Second); err == nil {
		n.Close()
		t.Error("a new connection was accepted during the outage")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	n, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatalf("still refused after the outage: %v", err)
	}
	defer n.Close()
	n.SetDeadline(time.Now().Add(10 * time.Second))
	roundTrip(t, n, bufio.NewReader(n))
}

func TestOutageEndsEarlyWhenCancelled(t *testing.T) {
	p, _ := open(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.Outage(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	n, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatalf("still refused: %v", err)
	}
	n.Close()
}

func TestOutageSaysSoIfItCannotComeBack(t *testing.T) {
	p, _ := open(t)
	done := make(chan error, 1)
	go func() { done <- p.Outage(context.Background(), 300*time.Millisecond) }()
	var thief net.Listener
	for thief == nil {
		thief, _ = net.Listen("tcp", p.Addr())
		time.Sleep(time.Millisecond)
	}
	defer thief.Close()
	if err := <-done; err == nil {
		t.Fatal("no error, though another program has the address")
	}
}

func TestCloseDuringOutage(t *testing.T) {
	p, _ := open(t)
	done := make(chan error, 1)
	go func() { done <- p.Outage(context.Background(), 200*time.Millisecond) }()
	time.Sleep(50 * time.Millisecond)
	p.Close()
	<-done
	if n, err := net.DialTimeout("tcp", p.Addr(), 3*time.Second); err == nil {
		n.Close()
		t.Error("it is listening again after Close")
	}
}
