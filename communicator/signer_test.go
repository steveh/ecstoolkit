package communicator

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/steveh/ecstoolkit/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errNoCredentials = errors.New("no credentials")

func staticCredentials(creds aws.Credentials, err error) aws.CredentialsProviderFunc {
	return func(context.Context) (aws.Credentials, error) { return creds, err }
}

func TestOpenSignsTheDial(t *testing.T) {
	t.Parallel()

	keys := aws.Credentials{AccessKeyID: "AKID", SecretAccessKey: "SECRET", SessionToken: "SESSION"}

	tests := []struct {
		name      string
		signer    *Signer
		query     string
		wantAuth  string // substring of the Authorization header; empty means unsigned
		wantToken string
		wantErr   error
	}{
		{
			name:      "signs for ssmmessages in the region",
			signer:    &Signer{Region: "us-east-1", Credentials: staticCredentials(keys, nil)},
			wantAuth:  "Credential=AKID/",
			wantToken: "SESSION",
		},
		{name: "dials unsigned without a signer"},
		{
			name:   "dials unsigned when the URL is presigned",
			signer: &Signer{Region: "us-east-1", Credentials: staticCredentials(keys, nil)},
			query:  "X-Amz-Signature=abc",
		},
		{
			name:    "fails when credentials cannot be retrieved",
			signer:  &Signer{Region: "us-east-1", Credentials: staticCredentials(aws.Credentials{}, errNoCredentials)},
			wantErr: errNoCredentials,
		},
		{
			name:   "dials unsigned with anonymous credentials",
			signer: &Signer{Region: "us-east-1", Credentials: aws.AnonymousCredentials{}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var got http.Header

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Clone()

				handlerToBeTested(w, r)
			}))
			t.Cleanup(srv.Close)

			u, _ := url.Parse(srv.URL)
			u.Scheme = "ws"
			u.RawQuery = tc.query

			channel, err := NewWebSocketChannel(u.String(), defaultChannelToken, tc.signer, log.NewMockLog())
			require.NoError(t, err)

			if tc.wantErr != nil {
				require.ErrorIs(t, channel.Open(), tc.wantErr)
				assert.Nil(t, got, "the server is not dialed")

				return
			}

			require.NoError(t, channel.Open())
			require.NoError(t, channel.Close())

			auth := got.Get("Authorization")

			if tc.wantAuth == "" {
				assert.Empty(t, auth)

				return
			}

			assert.Contains(t, auth, tc.wantAuth)
			assert.Contains(t, auth, "/us-east-1/ssmmessages/aws4_request")
			assert.Equal(t, tc.wantToken, got.Get("X-Amz-Security-Token"))
		})
	}
}
