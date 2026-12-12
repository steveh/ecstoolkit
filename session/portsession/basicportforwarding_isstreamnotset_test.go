package portsession

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBasicPortForwardingIsStreamNotSet(t *testing.T) {
	t.Parallel()

	t.Run("reports no stream before one is accepted", func(t *testing.T) {
		t.Parallel()

		assert.True(t, (&BasicPortForwarding{}).IsStreamNotSet())
	})

	t.Run("reports a stream once one is accepted", func(t *testing.T) {
		t.Parallel()

		assert.False(t, (&BasicPortForwarding{stream: &closeRecorder{}}).IsStreamNotSet())
	})
}
