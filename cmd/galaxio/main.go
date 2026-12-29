package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// main runs galaxio. The first interrupt cancels the context the commands run
// under, so that work which polls it stops where it is and reports why; a
// second one ends the process, for work that does not. stop runs before
// os.Exit, which no defer would.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)
	code := executeContext(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()

	os.Exit(code)
}
