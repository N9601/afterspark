package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/N9601/afterspark/internal/proxy"
)

func runProxy(ctx context.Context, args []string) (int, error) {
	fs := flag.NewFlagSet("proxy", flag.ContinueOnError)
	listen := fs.String("listen", "localhost:7001", "address your app should connect to")
	to := fs.String("to", "", "address of the real dependency")
	shock := fs.Duration("shock", 10*time.Second, "how long each shock lasts")
	delay := fs.Duration("delay", time.Second, "how late replies are during a shock")
	if err := fs.Parse(args); err != nil {
		return exitError, err
	}
	if *to == "" {
		return exitError, errors.New("--to is needed: the address of the dependency to slow down")
	}

	p, err := proxy.Start(*listen, *to)
	if err != nil {
		return exitError, err
	}
	defer p.Close()
	fmt.Printf("forwarding %s to %s\npress Enter for a %v shock, Ctrl+C to quit\n", p.Addr(), *to, *shock)

	enter := make(chan struct{})
	go func() {
		defer close(enter)
		for in := bufio.NewScanner(os.Stdin); in.Scan(); {
			enter <- struct{}{}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return exitOK, nil
		case _, ok := <-enter:
			if !ok {
				enter = nil // no keyboard, such as in the background: just forward
				continue
			}
		}
		fmt.Printf("shock: replies are %v late for %v\n", *delay, *shock)
		if err := p.Shock(ctx, *delay, *shock); err != nil {
			return exitOK, nil
		}
		fmt.Println("shock over")
	}
}
