package shellsession

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errTerminate = errors.New("terminate failed")

func TestEscapeFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		reads         []string // each is one read from stdin
		wantSent      string
		wantOut       string
		wantTerminate bool
	}{
		{name: "sends ordinary input", reads: []string{"hello"}, wantSent: "hello"},
		{name: "sends nothing for an empty read", reads: []string{""}},
		{name: "sends a held tilde after an empty read", reads: []string{"\n~", "", "x"}, wantSent: "\n~x"},
		{name: "sends a tilde that does not follow a newline", reads: []string{"a~."}, wantSent: "a~."},
		{name: "sends a tilde at the start of the session", reads: []string{"~."}, wantSent: "~."},
		{name: "terminates on ~. after a newline", reads: []string{"\n", "~", "."}, wantSent: "\n", wantTerminate: true},
		{name: "terminates on ~. after a carriage return", reads: []string{"\r", "~", "."}, wantSent: "\r", wantTerminate: true},
		{name: "terminates on ~. in one read", reads: []string{"ls\r", "~."}, wantSent: "ls\r", wantTerminate: true},
		{name: "prints help on ~?", reads: []string{"\n~?"}, wantSent: "\n", wantOut: escapeHelp},
		{name: "needs a new newline after help", reads: []string{"\n~?", "~."}, wantSent: "\n~.", wantOut: escapeHelp},
		{name: "sends one tilde for ~~", reads: []string{"\n~~"}, wantSent: "\n~"},
		{name: "needs a new newline after ~~", reads: []string{"\n~~."}, wantSent: "\n~."},
		{name: "sends an unknown command with its tilde", reads: []string{"\n", "~", "x"}, wantSent: "\n~x"},
		{name: "a byte after the newline cancels the escape", reads: []string{"\na~."}, wantSent: "\na~."},
		{name: "stops recognising escapes after ~-", reads: []string{"\n~-", "\n~.rest"}, wantSent: "\n\n~.rest", wantOut: escapeDisabled},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var (
				f         escapeFilter
				sent, out bytes.Buffer
				terminate bool
			)

			for _, read := range tc.reads {
				toSend, term, err := f.filter([]byte(read), &out)
				require.NoError(t, err)

				sent.Write(toSend)

				terminate = terminate || term
			}

			assert.Equal(t, tc.wantSent, sent.String())
			assert.Equal(t, tc.wantOut, out.String())
			assert.Equal(t, tc.wantTerminate, terminate)
		})
	}
}

func TestForwardInputTerminatesOnEscape(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		terminateErr error
	}{
		{name: "terminates and stops the session"},
		{name: "stops the session when terminating fails", terminateErr: errTerminate},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var terminated, shutdown bool

			rec := &sendRecorder{ISessionTypeSupport: closeRecorder{}}
			s := &ShellSession{
				session:  rec,
				logger:   log.NewMockLog(),
				shutdown: func() { shutdown = true },
				terminate: func(context.Context) error {
					terminated = true

					return tc.terminateErr
				},
			}

			err := s.forwardInput(t.Context(), strings.NewReader("ls\r~.exit\r"))

			require.ErrorIs(t, err, tc.terminateErr)
			assert.True(t, terminated)
			assert.True(t, shutdown)
			assert.Empty(t, rec.sent, "nothing is sent once ~. is read")
		})
	}
}

func TestEscapeHelpListsEveryCommand(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"~?", "~~", "~-", "~."} {
		assert.Contains(t, escapeHelp, "\r\n  "+command+" - ")
	}

	assert.True(t, strings.HasSuffix(escapeHelp, "\r\n"))
}
