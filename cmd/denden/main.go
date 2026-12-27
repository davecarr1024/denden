// Command denden runs the Denden services.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/work"
)

// implementations are what a worker can do besides what this program is for.
// Only the image for the container tests has any.
var implementations []work.Implementation

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	code := app.Run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr, implementations...)
	stop()
	os.Exit(code)
}
