package session

import (
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTerminateSession(t *testing.T) {
	t.Parallel()

	t.Run("terminates the session", func(t *testing.T) {
		t.Parallel()

		s := &Session{
			ssmClient: newTestSSMClient(t, http.StatusOK, `{"SessionId":"session-1"}`),
			sessionID: "session-1", logger: slog.New(slog.DiscardHandler),
		}

		require.NoError(t, s.TerminateSession(t.Context()))
	})

	t.Run("reports a failure to terminate", func(t *testing.T) {
		t.Parallel()

		s := &Session{
			ssmClient: newTestSSMClient(t, http.StatusBadRequest, `{"__type":"DoesNotExistException","message":"gone"}`),
			sessionID: "session-1", logger: slog.New(slog.DiscardHandler),
		}

		require.ErrorContains(t, s.TerminateSession(t.Context()), "terminating session")
	})
}
