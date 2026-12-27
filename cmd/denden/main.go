// Command denden runs the Denden services.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/davecarr1024/denden/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	code := app.Run(ctx, os.Args[1:], os.Getenv, os.Stdout)
	stop()
	os.Exit(code)
}
