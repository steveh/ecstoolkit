package portsession

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

var errStopFailed = errors.New("stop failed")

func TestPortSessionStop(t *testing.T) {
	t.Parallel()

	t.Run("stops the port session type", func(t *testing.T) {
		t.Parallel()

		s := &PortSession{portSessionType: stubPortSession{}}

		require.NoError(t, s.Stop())
	})

	t.Run("returns a failure to stop", func(t *testing.T) {
		t.Parallel()

		s := &PortSession{portSessionType: stubPortSession{stopErr: errStopFailed}}

		require.ErrorIs(t, s.Stop(), errStopFailed)
	})
}
