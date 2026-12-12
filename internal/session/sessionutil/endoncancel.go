package sessionutil

import (
	"context"
	"errors"
	"time"
)

// EndTimeout bounds the work that ends a session after the caller cancelled its context.
const EndTimeout = 5 * time.Second

// EndOnCancel returns what run returns, unless ctx is cancelled first. Then it calls end
// on a context that is not cancelled but times out after EndTimeout, waits for run to
// return, and returns ctx.Err() joined with the error from end.
func EndOnCancel(ctx context.Context, run func() error, end func(context.Context) error) error {
	ended := make(chan error, 1)

	stop := context.AfterFunc(ctx, func() {
		endCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), EndTimeout)
		defer cancel()

		ended <- end(endCtx)
	})

	err := run()

	if stop() {
		return err
	}

	return errors.Join(ctx.Err(), <-ended)
}
