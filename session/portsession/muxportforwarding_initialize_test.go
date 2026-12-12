package portsession

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSmuxConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		agentVersion     string
		wantKeepAliveOff bool
		wantLog          bool
	}{
		{name: "disables keepalive after the supported version", agentVersion: "3.1.1512.0", wantKeepAliveOff: true},
		{name: "keeps keepalive at the supported version", agentVersion: "3.1.1511.0"},
		{name: "keeps keepalive and logs an invalid version", agentVersion: "not-a-version", wantLog: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer

			logger := log.NewSlogger(slog.New(slog.NewTextHandler(&buf, nil)))

			cfg := smuxConfig(tc.agentVersion, logger)

			assert.Equal(t, tc.wantKeepAliveOff, cfg.KeepAliveDisabled)

			if tc.wantLog {
				assert.Contains(t, buf.String(), "Checking smux keepalive support")
			} else {
				assert.Empty(t, buf.String())
			}
		})
	}
}

func TestMuxPortForwardingInitialize(t *testing.T) {
	t.Parallel()

	t.Run("connects the MGS side to the mux client", func(t *testing.T) {
		t.Parallel()

		// Unix socket paths are limited to about 100 bytes, too short for t.TempDir on macOS.
		dir, err := os.MkdirTemp("", "mux") //nolint:usetesting // t.TempDir is too long for a unix socket path
		require.NoError(t, err)

		t.Cleanup(func() { _ = os.RemoveAll(dir) })

		p := &MuxPortForwarding{socketFile: filepath.Join(dir, "s.sock"), logger: log.NewMockLog()}

		require.NoError(t, p.initialize("3.1.1512.0"))
		t.Cleanup(func() { _ = p.Stop() })

		require.NotNil(t, p.mgsConn)
		require.NotNil(t, p.muxClient)
		assert.False(t, p.muxClient.session.IsClosed())

		// Opening a mux stream writes a SYN frame the MGS side can read.
		_, err = p.muxClient.session.OpenStream()
		require.NoError(t, err)

		frame := make([]byte, 8)
		_, err = io.ReadFull(p.mgsConn.conn, frame)
		require.NoError(t, err)
	})

	t.Run("reports a failure to listen", func(t *testing.T) {
		t.Parallel()

		p := &MuxPortForwarding{socketFile: filepath.Join(t.TempDir(), "missing", "s.sock"), logger: log.NewMockLog()}

		require.ErrorContains(t, p.initialize("3.1.1512.0"), "creating new listener")
	})
}
