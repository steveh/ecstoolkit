package portsession

import (
	"encoding/binary"
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/steveh/ecstoolkit/message"
	"github.com/stretchr/testify/require"
)

func TestMuxPortForwardingWriteStreamFlag(t *testing.T) {
	t.Parallel()

	flagPayload := func(flag message.PayloadTypeFlag) []byte {
		return binary.BigEndian.AppendUint32(nil, uint32(flag))
	}

	tests := []struct {
		name    string
		payload []byte
		wantErr error
		wantMsg string
	}{
		{name: "ignores a flag other than a port connection error", payload: flagPayload(message.DisconnectToPort)},
		{name: "reports a port connection error", payload: flagPayload(message.ConnectToPortError), wantErr: ErrConnectionFailed},
		{name: "reports a payload too short for a flag", payload: []byte{1}, wantMsg: "reading flag from buffer"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			p := &MuxPortForwarding{logger: log.NewMockLog()}

			err := p.WriteStream(message.ClientMessage{PayloadType: uint32(message.Flag), Payload: tc.payload})

			switch {
			case tc.wantErr != nil:
				require.ErrorIs(t, err, tc.wantErr)
			case tc.wantMsg != "":
				require.ErrorContains(t, err, tc.wantMsg)
			default:
				require.NoError(t, err)
			}
		})
	}
}
