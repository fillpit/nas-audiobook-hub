//go:build !unix

package main

import (
	"context"

	"nas-audiobook-hub/internal/db"
)

func startDiagnosticSignalHandler(_ context.Context, _ *db.Store) {}
