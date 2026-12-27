// Command vela-auth serves Vela's independent identity database.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"go.xchunk.org/vela/internal/auth/authcmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := authcmd.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "vela-auth:", err)
		os.Exit(1)
	}
}
