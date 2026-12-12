package sessionutil

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	errRun = errors.New("run failed")
	errEnd = errors.New("end failed")
)

func TestEndOnCancel(t *testing.T) {
	t.Parallel()

	t.Run("returns what run returns without ending when ctx is not cancelled", func(t *testing.T) {
		t.Parallel()

		ended := false

		err := EndOnCancel(t.Context(), func() error { return errRun }, func(context.Context) error {
			ended = true

			return nil
		})

		require.ErrorIs(t, err, errRun)
		assert.False(t, ended)
	})

	t.Run("ends on a live context with a deadline when ctx is cancelled", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		release := make(chan struct{})

		var (
			endErr      error
			hasDeadline bool
		)

		run := func() error {
			cancel()
			<-release

			return errRun
		}

		end := func(endCtx context.Context) error {
			endErr = endCtx.Err()
			_, hasDeadline = endCtx.Deadline()

			close(release)

			return nil
		}

		err := EndOnCancel(ctx, run, end)

		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, errRun)
		require.NoError(t, endErr)
		assert.True(t, hasDeadline)
	})

	t.Run("returns the end error with ctx.Err()", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())

		err := EndOnCancel(ctx, func() error {
			cancel()

			return nil
		}, func(context.Context) error { return errEnd })

		require.ErrorIs(t, err, context.Canceled)
		require.ErrorIs(t, err, errEnd)
	})
}
