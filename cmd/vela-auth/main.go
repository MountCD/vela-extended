// Command vela-auth serves Vela's independent identity database.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"go.xchunk.org/vela/internal/auth/authcmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := authcmd.Main(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
