// Command afterspark tests whether a running app recovers after a brief fault.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/N9601/afterspark/internal/proxy"
)

const usage = `usage: afterspark proxy --to host:port [--listen host:port] [--shock 10s] [--delay 1s]

proxy   sit in front of something your app depends on, and slow its replies
        down for a while each time you press Enter
`

func main() {
	if len(os.Args) < 2 || os.Args[1] != "proxy" {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := runProxy(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "afterspark:", err)
		os.Exit(1)
	}
}

func runProxy(args []string) error {
	fs := flag.NewFlagSet("proxy", flag.ExitOnError)
	listen := fs.String("listen", "localhost:7001", "address your app should connect to")
	to := fs.String("to", "", "address of the real dependency")
	shock := fs.Duration("shock", 10*time.Second, "how long each shock lasts")
	delay := fs.Duration("delay", time.Second, "how late replies are during a shock")
	fs.Parse(args)
	if *to == "" {
		return fmt.Errorf("--to is needed: the address of the dependency to slow down")
	}

	p, err := proxy.Start(*listen, *to)
	if err != nil {
		return err
	}
	defer p.Close()
	fmt.Printf("forwarding %s to %s\npress Enter for a %v shock, Ctrl+C to quit\n", p.Addr(), *to, *shock)
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		fmt.Printf("shock: replies are %v late for %v\n", *delay, *shock)
		if err := p.Shock(context.Background(), *delay, *shock); err != nil {
			return err
		}
		fmt.Println("shock over")
	}
	return nil
}
