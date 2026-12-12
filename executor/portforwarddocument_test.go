package executor

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPortForwardDocument(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		options    PortForwardOptions
		wantDoc    string
		wantParams map[string][]string
	}{
		{
			name:       "forwards to the container without a host",
			options:    PortForwardOptions{RemotePort: 5432, LocalPort: 15432},
			wantDoc:    "AWS-StartPortForwardingSession",
			wantParams: map[string][]string{"portNumber": {"5432"}, "localPortNumber": {"15432"}},
		},
		{
			name:       "forwards to a remote host",
			options:    PortForwardOptions{Host: "db.internal", RemotePort: 5432, LocalPort: 15432},
			wantDoc:    "AWS-StartPortForwardingSessionToRemoteHost",
			wantParams: map[string][]string{"portNumber": {"5432"}, "localPortNumber": {"15432"}, "host": {"db.internal"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc, params := portForwardDocument(&tc.options)

			assert.Equal(t, tc.wantDoc, doc)
			assert.Equal(t, tc.wantParams, params)
		})
	}
}
