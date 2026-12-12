package retry

import (
	"math"
	"time"
)

// Retryer defines the interface for retry operations.
type Retryer interface {
	Call() error
	NextSleepTime(attempt int32) time.Duration
}

// RepeatableExponentialRetryer implements exponential backoff retry strategy.
type RepeatableExponentialRetryer struct {
	CallableFunc        func() error
	GeometricRatio      float64
	InitialDelayInMilli int
	MaxDelayInMilli     int
	MaxAttempts         int
}

// NextSleepTime calculates the next delay of retry.
func (r *RepeatableExponentialRetryer) NextSleepTime(attempt int) time.Duration {
	return time.Duration(float64(r.InitialDelayInMilli)*math.Pow(r.GeometricRatio, float64(attempt))) * time.Millisecond
}

// Call calls the operation and does exponential retry if error happens.
//
//nomutant:all wiring only; the retry logic is in call.
func (r *RepeatableExponentialRetryer) Call() error {
	return r.call(time.Sleep)
}

// call holds Call's retry logic, with sleep injected so tests can observe the backoff.
func (r *RepeatableExponentialRetryer) call(sleep func(time.Duration)) error {
	attempt := 0
	failedAttemptsSoFar := 0

	for {
		err := r.CallableFunc()
		if err == nil || failedAttemptsSoFar == r.MaxAttempts {
			return err
		}

		delay := r.NextSleepTime(attempt)
		if int(delay/time.Millisecond) > r.MaxDelayInMilli {
			attempt = 0
			delay = r.NextSleepTime(attempt)
		}

		sleep(delay)

		attempt++
		failedAttemptsSoFar++
	}
}
