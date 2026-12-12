package shellsession

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errRestore = errors.New("restore failed")

func TestWithRestoreError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		err        error
		restoreErr error
		wantErr    error
		wantMsg    string
		wantLog    bool
	}{
		{name: "returns nil when both succeed"},
		{name: "keeps the error when restore succeeds", err: errMock, wantErr: errMock},
		{name: "returns the restore error when there is no other error", restoreErr: errRestore, wantErr: errRestore, wantMsg: "restoring terminal state"},
		{name: "keeps the error and logs the restore error", err: errMock, restoreErr: errRestore, wantErr: errMock, wantLog: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer

			s := &ShellSession{logger: log.NewSlogger(slog.New(slog.NewTextHandler(&buf, nil)))}

			err := s.withRestoreError(tc.err, tc.restoreErr)

			if tc.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.wantErr)
			}

			if tc.wantMsg != "" {
				require.ErrorContains(t, err, tc.wantMsg)
			}

			if tc.wantLog {
				assert.Contains(t, buf.String(), "Error restoring terminal state")
			} else {
				assert.Empty(t, buf.String())
			}
		})
	}
}
