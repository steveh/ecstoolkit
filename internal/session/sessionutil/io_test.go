package sessionutil

import (
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNotifySignals(t *testing.T) {
	t.Run("returns the given channel", func(t *testing.T) {
		given := make(chan os.Signal)

		got, stop := NotifySignals(given)
		stop()

		assert.Equal(t, (<-chan os.Signal)(given), got)
	})

	t.Run("receives control signals until stopped", func(t *testing.T) {
		// guard keeps SIGINT from ending the test process once the helper stops.
		guard := make(chan os.Signal, 2)
		signal.Notify(guard, syscall.SIGINT)
		t.Cleanup(func() { signal.Stop(guard) })

		got, stop := NotifySignals(nil)

		require.NoError(t, syscall.Kill(syscall.Getpid(), syscall.SIGINT))

		select {
		case sig := <-got:
			assert.Equal(t, syscall.SIGINT, sig)
		case <-time.After(time.Second):
			t.Fatal("no signal before stop")
		}

		<-guard
		stop()

		require.NoError(t, syscall.Kill(syscall.Getpid(), syscall.SIGINT))
		<-guard

		select {
		case sig := <-got:
			t.Fatalf("received %v after stop", sig)
		case <-time.After(100 * time.Millisecond):
		}
	})
}
