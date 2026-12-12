package shellsession

import (
	"log/slog"
	"testing"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSendSizeIfChanged(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		last     message.SizeData
		width    int
		height   int
		sizeErr  error
		sendErr  error
		wantSent []string
		wantSize message.SizeData
		wantErr  error
	}{
		{
			name:     "sends a new size",
			last:     message.SizeData{Cols: 80, Rows: 24},
			width:    120,
			height:   40,
			wantSent: []string{`{"cols":120,"rows":40}`},
			wantSize: message.SizeData{Cols: 120, Rows: 40},
		},
		{
			name:     "sends a new height at the same width",
			last:     message.SizeData{Cols: 120, Rows: 24},
			width:    120,
			height:   40,
			wantSent: []string{`{"cols":120,"rows":40}`},
			wantSize: message.SizeData{Cols: 120, Rows: 40},
		},
		{
			name:     "sends nothing when the size is unchanged",
			last:     message.SizeData{Cols: 120, Rows: 40},
			width:    120,
			height:   40,
			wantSize: message.SizeData{Cols: 120, Rows: 40},
		},
		{
			name:     "sends the default size when the terminal size is unknown",
			sizeErr:  errMock,
			wantSent: []string{`{"cols":300,"rows":100}`},
			wantSize: message.SizeData{Cols: 300, Rows: 100},
		},
		{
			name:     "returns the send error",
			width:    120,
			height:   40,
			sendErr:  errMock,
			wantSent: []string{`{"cols":120,"rows":40}`},
			wantSize: message.SizeData{Cols: 120, Rows: 40},
			wantErr:  errMock,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := &sendRecorder{sendErr: tc.sendErr}
			s := &ShellSession{
				session:  rec,
				SizeData: tc.last,
				logger:   slog.New(slog.DiscardHandler),
				terminal: true,
				terminalSizer: func(_ int) (int, int, error) {
					return tc.width, tc.height, tc.sizeErr
				},
			}

			err := s.sendSizeIfChanged(t.Context())

			require.ErrorIs(t, err, tc.wantErr)

			sent := make([]string, 0, len(rec.sent))
			for _, b := range rec.sent {
				sent = append(sent, string(b))
			}

			if tc.wantSent == nil {
				assert.Empty(t, sent)
			} else {
				assert.Equal(t, tc.wantSent, sent)
			}

			assert.Equal(t, tc.wantSize, s.SizeData)
		})
	}
}
