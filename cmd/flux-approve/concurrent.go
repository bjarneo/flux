package main

import (
	"context"
	"errors"
)

type authenticate func(context.Context) error

var errDismissed = errors.New("desktop authentication dismissed")

// A failed phone never interrupts local authentication. A missing desktop
// returns control to the terminal immediately. Only the original sudo
// transaction consumes a result, even if both methods finish together.
func concurrent(parent context.Context, phone, desktop authenticate) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	local := make(chan error, 1)
	remote := make(chan error, 1)
	go func() { remote <- phone(ctx) }()
	go func() { local <- desktop(ctx) }()
	var result error
	select {
	case <-ctx.Done():
		<-remote
		<-local
		result = ctx.Err()
	case result = <-local:
		cancel()
		<-remote
	case result = <-remote:
		if result != nil {
			result = <-local
		} else {
			cancel()
			<-local
		}
	}
	if parent.Err() != nil {
		return parent.Err()
	}
	return result
}
