package retry

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errCall = errors.New("call failed")

func TestRepeatableExponentialRetryerCall(t *testing.T) {
	t.Parallel()

	ms := time.Millisecond

	tests := []struct {
		name        string
		failures    int
		maxAttempts int
		wantCalls   int
		wantSleeps  []time.Duration
		wantErr     error
	}{
		{
			name:        "retries with growing delays until the call succeeds",
			failures:    2,
			maxAttempts: 5,
			wantCalls:   3,
			wantSleeps:  []time.Duration{10 * ms, 20 * ms},
		},
		{
			name:        "returns the last error after the maximum retries",
			failures:    100,
			maxAttempts: 2,
			wantCalls:   3,
			wantSleeps:  []time.Duration{10 * ms, 20 * ms},
			wantErr:     errCall,
		},
		{
			name:        "restarts the backoff once the delay passes the maximum",
			failures:    100,
			maxAttempts: 5,
			wantCalls:   6,
			wantSleeps:  []time.Duration{10 * ms, 20 * ms, 40 * ms, 10 * ms, 20 * ms},
			wantErr:     errCall,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			calls := 0
			r := RepeatableExponentialRetryer{
				CallableFunc: func() error {
					calls++
					if calls <= tc.failures {
						return errCall
					}

					return nil
				},
				GeometricRatio:      2,
				InitialDelayInMilli: 10,
				MaxDelayInMilli:     40,
				MaxAttempts:         tc.maxAttempts,
			}

			var sleeps []time.Duration

			err := r.call(func(d time.Duration) { sleeps = append(sleeps, d) })

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantCalls, calls)
			assert.Equal(t, tc.wantSleeps, sleeps)
		})
	}
}
