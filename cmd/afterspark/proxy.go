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
	"github.com/N9601/afterspark/internal/report"
)

func runProxy(ctx context.Context, args []string) (int, error) {
	fs := flag.NewFlagSet("proxy", flag.ContinueOnError)
	listen := fs.String("listen", "localhost:7001", "address your app should connect to")
	to := fs.String("to", "", "address of the real dependency")
	fault := fs.String("fault", report.Slow, faultHelp)
	length := fs.Duration("shock", 10*time.Second, "how long each shock lasts")
	delay := fs.Duration("delay", time.Second, "how late replies are during a slow shock")
	if err := fs.Parse(args); err != nil {
		return exitError, err
	}
	if *to == "" {
		return exitError, errors.New("--to is needed: the address of the dependency to disturb")
	}
	if err := checkFault(*fault, *delay); err != nil {
		return exitError, err
	}

	p, err := proxy.Start(*listen, *to)
	if err != nil {
		return exitError, err
	}
	defer p.Close()
	fmt.Printf("forwarding %s to %s\npress Enter for a %v shock, Ctrl+C to quit\n", p.Addr(), *to, *length)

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
		fmt.Println("shock:", report.Shock(*fault, *delay, *length))
		if err := shock(ctx, p, *fault, *delay, *length); ctx.Err() != nil {
			return exitOK, nil
		} else if err != nil {
			return exitError, err
		}
		fmt.Println("shock over")
	}
}
