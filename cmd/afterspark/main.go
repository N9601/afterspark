// Command afterspark tests whether a running app recovers after a brief fault.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
)

const usage = `Afterspark tests whether a running app recovers after a brief fault.

usage: afterspark <command> [flags]

  demo    see it work on two small built-in apps, with nothing to set up
  test    shock the app once and say whether it recovers
  find    find the load at which the app stops recovering
  proxy   only disturb a dependency, each time you press Enter
  version print the version

Run "afterspark <command> --help" for the flags. Use it only on a test copy of
an app you own: it is meant to push that app into an outage.
`

// Exit codes, so a script or a CI job can act on the answer.
const (
	exitOK     = 0 // the app recovers
	exitFailed = 1 // the app does not recover
	exitError  = 2 // the test could not be run
	exitUnsure = 3 // the test ran but gives no answer
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	code, err := run(ctx, os.Args[1:])
	if err != nil {
		if errors.Is(err, context.Canceled) {
			err = errors.New("stopped")
		}
		fmt.Fprintln(os.Stderr, "afterspark:", err)
	}
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string) (int, error) {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return exitError, nil
	}
	commands := map[string]func(context.Context, []string) (int, error){
		"demo":  runDemo,
		"test":  runTest,
		"find":  runFind,
		"proxy": runProxy,
	}
	switch cmd, ok := commands[args[0]]; {
	case ok:
		code, err := cmd(ctx, args[1:])
		if errors.Is(err, flag.ErrHelp) {
			return exitOK, nil
		}
		return code, err
	case args[0] == "version" || args[0] == "--version":
		version := "unknown"
		if info, ok := debug.ReadBuildInfo(); ok {
			version = info.Main.Version
		}
		fmt.Println("afterspark", version)
		return exitOK, nil
	case args[0] == "help" || args[0] == "-h" || args[0] == "--help":
		fmt.Print(usage)
		return exitOK, nil
	default:
		return exitError, fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
	}
}
