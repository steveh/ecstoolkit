package sessionutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewListener(t *testing.T) {
	t.Parallel()

	t.Run("listens on the unix socket", func(t *testing.T) {
		t.Parallel()

		dir, err := os.MkdirTemp("", "nl") //nolint:usetesting // t.TempDir is too long for a unix socket path
		require.NoError(t, err)

		t.Cleanup(func() { _ = os.RemoveAll(dir) })

		address := filepath.Join(dir, "s")

		listener, err := NewListener(address)
		require.NoError(t, err)

		t.Cleanup(func() { _ = listener.Close() })

		assert.Equal(t, address, listener.Addr().String())
	})

	t.Run("returns a failure to listen", func(t *testing.T) {
		t.Parallel()

		listener, err := NewListener(filepath.Join(t.TempDir(), "missing", "s"))

		require.ErrorContains(t, err, "creating unix socket listener")
		assert.Nil(t, listener)
	})
}
