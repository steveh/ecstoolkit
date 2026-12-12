package session

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestSSMClient returns an SSM client whose ResumeSession is answered with the given status and body.
func newTestSSMClient(t *testing.T, status int, body string) *ssm.Client {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return ssm.New(ssm.Options{
		Region:           "us-east-1",
		BaseEndpoint:     aws.String(srv.URL),
		Credentials:      aws.AnonymousCredentials{},
		HTTPClient:       srv.Client(),
		RetryMaxAttempts: 1,
	})
}

func TestGetResumeSessionParams(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		body    string
		want    string
		wantURL string
		wantMsg string
	}{
		{name: "returns the new token", status: http.StatusOK, body: `{"SessionId":"session-1","TokenValue":"new-token"}`, want: "new-token"},
		{
			name: "returns the new stream URL", status: http.StatusOK,
			body: `{"SessionId":"session-1","TokenValue":"new-token","StreamUrl":"wss://example.invalid/new"}`,
			want: "new-token", wantURL: "wss://example.invalid/new",
		},
		{name: "returns an empty token when none is given", status: http.StatusOK, body: `{"SessionId":"session-1"}`},
		{
			name: "reports a failure to resume", status: http.StatusBadRequest,
			body: `{"__type":"DoesNotExistException","message":"gone"}`, wantMsg: "resuming session",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s := &Session{ssmClient: newTestSSMClient(t, tc.status, tc.body), sessionID: "session-1", logger: log.NewMockLog()}

			got, gotURL, err := s.getResumeSessionParams(t.Context())

			if tc.wantMsg == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantMsg)
			}

			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.wantURL, gotURL)
		})
	}
}
