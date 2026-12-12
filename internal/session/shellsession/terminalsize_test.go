package shellsession

import (
	"errors"
	"testing"

	"github.com/steveh/ecstoolkit/internal/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errNotATerminal = errors.New("not a terminal")

func TestGetTerminalSize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		width      int
		height     int
		sizerErr   error
		wantWidth  uint32
		wantHeight uint32
		wantErr    error
	}{
		{name: "returns the terminal size", width: 80, height: 24, wantWidth: 80, wantHeight: 24},
		{name: "returns the sizer error", sizerErr: errNotATerminal, wantErr: errNotATerminal},
		{name: "rejects a negative width", width: -1, height: 24, wantErr: util.ErrNegativeValue},
		{name: "rejects a negative height", width: 80, height: -1, wantErr: util.ErrNegativeValue},
		{name: "rejects a zero width", width: 0, height: 24, wantErr: ErrZeroWidthOrHeight},
		{name: "rejects a zero height", width: 80, height: 0, wantErr: ErrZeroWidthOrHeight},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s := &ShellSession{terminalSizer: func(_ int) (int, int, error) { return tc.width, tc.height, tc.sizerErr }}

			width, height, err := s.getTerminalSize()

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantWidth, width)
			assert.Equal(t, tc.wantHeight, height)
		})
	}
}
