// Package auth provides token providers and an authenticated HTTP client
// wrapper for the QuantumBPM SDK. ClientCredentialsTokenProvider fetches
// tokens from any OIDC provider and StaticTokenProvider supplies a fixed
// bearer token. Implement TokenProvider to plug in any other token source.
package auth

import (
	"context"
	"net/http"

	"github.com/QuantumBPM/quantum-go-sdk/v2/generated"
)

// TokenProvider returns a valid access token for the next request. The
// provider is invoked on every request and is responsible for caching.
type TokenProvider interface {
	Token(ctx context.Context) (string, error)
}

// TokenProviderFunc adapts a plain function to the TokenProvider interface.
type TokenProviderFunc func(ctx context.Context) (string, error)

func (f TokenProviderFunc) Token(ctx context.Context) (string, error) { return f(ctx) }

// NewClient returns a generated.ClientWithResponses that injects a Bearer
// token from the supplied TokenProvider into every request. It sends through
// a client that keeps up to 1000 idle connections to the server, unless opts
// pass another with generated.WithHTTPClient.
func NewClient(baseURL string, provider TokenProvider, opts ...generated.ClientOption) (*generated.ClientWithResponses, error) {
	editor := func(ctx context.Context, req *http.Request) error {
		token, err := provider.Token(ctx)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		return nil
	}
	opts = append([]generated.ClientOption{generated.WithHTTPClient(newHTTPClient()), generated.WithRequestEditorFn(editor)}, opts...)
	return generated.NewClientWithResponses(baseURL, opts...)
}

// newHTTPClient returns a client on Go's default transport that keeps an idle
// connection for each of up to 1000 waiting worker polls, where the default
// keeps 2, so a poll that returns does not close its connection.
func newHTTPClient() *http.Client {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Client{}
	}
	t = t.Clone()
	t.MaxIdleConns = 0
	t.MaxIdleConnsPerHost = 1000
	return &http.Client{Transport: t}
}
