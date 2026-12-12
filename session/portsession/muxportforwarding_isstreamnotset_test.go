package portsession

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMuxPortForwardingIsStreamNotSet(t *testing.T) {
	t.Parallel()

	t.Run("reports no stream before the mux client connects", func(t *testing.T) {
		t.Parallel()

		assert.True(t, (&MuxPortForwarding{muxClient: &MuxClient{}}).IsStreamNotSet())
	})

	t.Run("reports a stream once the mux client connects", func(t *testing.T) {
		t.Parallel()

		assert.False(t, (&MuxPortForwarding{muxClient: &MuxClient{conn: &closeRecorder{}}}).IsStreamNotSet())
	})
}
