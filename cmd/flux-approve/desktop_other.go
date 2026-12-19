//go:build !linux

package main

import (
	"context"

	"flux/internal/approve"
)

func authenticateSudo(ctx context.Context, o approve.Options, parent int) error {
	return approve.Run(ctx, o)
}
