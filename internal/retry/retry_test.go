package retry_test

import (
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/steveh/ecstoolkit/internal/retry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errAttempt = errors.New("attempt failed")

// failing returns a function that fails the first n calls, and counts every call.
func failing(n int, calls *int) func() error {
	return func() error {
		*calls++
		if *calls <= n {
			return fmt.Errorf("call %d: %w", *calls, errAttempt)
		}

		return nil
	}
}

func TestRetry(t *testing.T) {
	t.Parallel()

	t.Run("stops at the first success", func(t *testing.T) {
		t.Parallel()

		calls := 0

		require.NoError(t, retry.Retry(slog.New(slog.DiscardHandler), 5, time.Millisecond, failing(2, &calls)))
		assert.Equal(t, 3, calls)
	})

	t.Run("returns the last error after the given attempts", func(t *testing.T) {
		t.Parallel()

		calls := 0

		err := retry.Retry(slog.New(slog.DiscardHandler), 3, time.Millisecond, failing(10, &calls))

		require.ErrorIs(t, err, errAttempt)
		require.ErrorContains(t, err, "call 3")
		assert.Equal(t, 3, calls)
	})

	t.Run("does not call fn with no attempts", func(t *testing.T) {
		t.Parallel()

		calls := 0

		require.NoError(t, retry.Retry(slog.New(slog.DiscardHandler), 0, time.Millisecond, failing(10, &calls)))
		assert.Equal(t, 0, calls)
	})

	t.Run("doubles the sleep after each failure", func(t *testing.T) {
		t.Parallel()

		calls := 0
		start := time.Now()

		// Sleeps of 10, 20 and 40ms; without doubling they would total 30ms.
		require.Error(t, retry.Retry(slog.New(slog.DiscardHandler), 3, 10*time.Millisecond, failing(10, &calls)))
		assert.GreaterOrEqual(t, time.Since(start), 70*time.Millisecond)
	})
}
