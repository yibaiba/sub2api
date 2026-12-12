//go:build unit

package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestServiceTierBillingCanonicalOfficialHost(t *testing.T) {
	for _, baseURL := range []string{
		"https://api。openai。com/v1",
		"https://api．openai．com/v1",
		"https://api｡openai｡com/v1",
		"https://ａｐｉ.openai.com/v1",
		"https://api.openai.com。:443/v1",
	} {
		t.Run(baseURL, func(t *testing.T) {
			requireOfficialOpenAIDialTarget(t, baseURL)
			credentials := map[string]any{"base_url": baseURL}
			require.False(t, isCustomOpenAITierEndpoint(baseURL))
			err := validateOpenAITierEndpoint(credentials)
			require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
			account := &Account{
				Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
				Credentials: credentials,
				Extra:       map[string]any{OpenAIIgnoreDefaultServiceTierDowngradeExtraKey: true},
			}
			require.False(t, account.IsOpenAIIgnoreDefaultServiceTierDowngradeEnabled())
			require.Equal(t, "default", ResolveOpenAIServiceTierBilling(account, "priority", "default").Billing)
		})
	}
}

func requireOfficialOpenAIDialTarget(t *testing.T, baseURL string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, baseURL, nil)
	require.NoError(t, err)
	var destination string
	dialError := errors.New("test: recorded destination without network access")
	transport := &http.Transport{DialContext: func(_ context.Context, _, address string) (net.Conn, error) {
		destination = address
		return nil, dialError
	}}
	_, err = transport.RoundTrip(request)
	require.ErrorIs(t, err, dialError)
	host, port, err := net.SplitHostPort(destination)
	require.NoError(t, err)
	require.Equal(t, "api.openai.com", strings.TrimSuffix(host, "."))
	require.Equal(t, "443", port)
}

func TestServiceTierBillingCustomHostSpellings(t *testing.T) {
	for _, baseURL := range []string{
		"https://relay.example/v1", "https://中转.example/v1",
		"http://127.0.0.1:8080/v1", "http://[::1]:8080/v1",
		"http://[fe80::1%25eth0]:8080/v1",
	} {
		t.Run(baseURL, func(t *testing.T) {
			require.True(t, isCustomOpenAITierEndpoint(baseURL))
			require.NoError(t, validateOpenAITierEndpoint(map[string]any{"base_url": baseURL}))
		})
	}
}
