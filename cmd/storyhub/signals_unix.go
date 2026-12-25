//go:build unix

package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/logging"
)

func startDiagnosticSignalHandler(ctx context.Context, store *db.Store) {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGUSR1)

	go func() {
		defer signal.Stop(sigCh)
		for {
			select {
			case <-ctx.Done():
				return
			case <-sigCh:
				log.Printf("[DIAG] 收到 SIGUSR1 db={%s}", store.StatsSummary())
				logging.DumpGoroutines("SIGUSR1")
			}
		}
	}()
}
