package websocketutil_test

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/steveh/ecstoolkit/log"
	"github.com/steveh/ecstoolkit/websocketutil"
	"github.com/stretchr/testify/require"
)

var errDial = errors.New("dial refused by test dialer")

func TestNewWebsocketUtilUsesTheGivenDialer(t *testing.T) {
	t.Parallel()

	dialer := &websocket.Dialer{
		NetDialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			return nil, errDial
		},
	}

	ws := websocketutil.NewWebsocketUtil(log.NewMockLog(), dialer)
	conn, err := ws.OpenConnection("ws://example.invalid/", nil)

	require.ErrorIs(t, err, errDial)
	require.Nil(t, conn)
}
