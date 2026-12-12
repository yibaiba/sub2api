//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

// Keep this serial: the gateway resolver is process-scoped and changes after a sync.
func TestSettingService_PublicCodexVersionFollowsGatewayResolver(t *testing.T) {
	svc := NewSettingService(&settingPublicRepoStub{values: map[string]string{}}, &config.Config{})
	t.Cleanup(func() { SetCodexCanonicalUserAgentResolver(nil) })
	for _, version := range []string{"0.200.1", "0.200.2"} {
		SetCodexCanonicalUserAgentResolver(func() string {
			return "codex_cli_rs/" + version + codexCLIUserAgentSuffix
		})
		raw, err := svc.GetPublicSettingsForInjection(context.Background())
		require.NoError(t, err)
		payload, ok := raw.(*PublicSettingsInjectionPayload)
		require.True(t, ok)
		require.Equal(t, version, payload.CodexClientVersion)
		require.Equal(t, CodexCanonicalClientVersion(), payload.CodexClientVersion)
	}
}
