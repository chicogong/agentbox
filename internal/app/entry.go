package app

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// Main is the process entrypoint for the agentbox binary.
func Main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a := NewDefaultApp()
	if err := a.Run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
