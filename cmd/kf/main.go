package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/bailicode/kf/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	code := app.Run(ctx, os.Args[1:], app.Options{
		Argv0:  os.Args[0],
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	})
	os.Exit(code)
}
