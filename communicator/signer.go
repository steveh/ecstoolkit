package communicator

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

const (
	signingService = "ssmmessages"

	// emptyPayloadHash is the SHA-256 of an empty body, which is what a websocket dial sends.
	emptyPayloadHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// Signer holds what is needed to sign the websocket dial with SigV4.
type Signer struct {
	Region      string
	Credentials aws.CredentialsProvider
}

// header returns the SigV4 headers for dialing channelURL, or nil when the dial goes unsigned:
// the signer is nil, the URL is presigned, or the credentials are anonymous.
func (s *Signer) header(ctx context.Context, channelURL string) (http.Header, error) {
	if s == nil || s.Credentials == nil || aws.IsCredentialsProvider(s.Credentials, (*aws.AnonymousCredentials)(nil)) {
		return nil, nil //nolint:nilnil // no header and no error means an unsigned dial
	}

	presigned, err := isPresignedURL(channelURL)
	if err != nil || presigned {
		return nil, err
	}

	creds, err := s.Credentials.Retrieve(ctx)
	if err != nil {
		return nil, fmt.Errorf("retrieving credentials: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, channelURL, nil)
	if err != nil {
		return nil, fmt.Errorf("building request to sign: %w", err)
	}

	if err := v4.NewSigner().SignHTTP(ctx, creds, request, emptyPayloadHash, signingService, s.Region, time.Now()); err != nil {
		return nil, fmt.Errorf("signing request: %w", err)
	}

	return request.Header, nil
}

// isPresignedURL reports whether rawURL already carries SigV4 query parameters.
func isPresignedURL(rawURL string) (bool, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return false, fmt.Errorf("parsing stream URL: %w", err)
	}

	query := parsed.Query()

	if slices.ContainsFunc([]string{
		"X-Amz-Algorithm",
		"X-Amz-Credential",
		"X-Amz-Date",
		"X-Amz-Expires",
		"X-Amz-SignedHeaders",
		"X-Amz-Signature",
		"X-Amz-Security-Token",
	}, query.Has) {
		return true, nil
	}

	return false, nil
}
