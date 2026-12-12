//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestForwardGPT63VideoCallIDsAndMaxEffort(t *testing.T) {
	for _, accountType := range []string{AccountTypeOAuth, AccountTypeAPIKey} {
		for _, model := range []string{"gpt-6.3-astra", "gpt-6.3-astra-2026-12-11"} {
			for _, stream := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/stream=%t", accountType, model, stream), func(t *testing.T) {
					input := []any{
						map[string]any{"type": "video_read_call", "id": "vrc_123", "call_id": "call_read", "execution": "client", "video_id": "checkout", "status": "completed"},
						map[string]any{"type": "video_read_call_output", "call_id": "call_read", "execution": "client", "status": "completed", "output": "Media unavailable"},
						map[string]any{"type": "video_metadata_call", "id": "vmc_123", "call_id": "call_meta", "execution": "client", "video_id": "checkout", "status": "completed"},
						map[string]any{"type": "video_metadata_call_output", "call_id": "call_meta", "execution": "client", "status": "completed", "output": map[string]any{"duration_seconds": 12, "width": 1920, "height": 1080, "source_fps": 30, "has_audio": true}},
					}
					body, err := json.Marshal(map[string]any{
						"model": "public-video", "stream": stream, "instructions": "Video regression test.",
						"reasoning": map[string]any{"effort": "max"}, "input": input,
					})
					require.NoError(t, err)
					account := &Account{
						ID: 1, Platform: PlatformOpenAI, Type: accountType,
						Credentials: map[string]any{"api_key": "sk-test", "access_token": "test-access-token", "model_mapping": map[string]any{"public-video": model}},
					}
					capture := &httpUpstreamRecorder{err: errors.New("stop after capturing request")}
					gateway := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: capture}
					_, err = gateway.Forward(context.Background(), adaptiveProtocolTestContext("/v1/responses", body), account, body)
					var failover *UpstreamFailoverError
					require.ErrorAs(t, err, &failover)
					require.Equal(t, http.StatusBadGateway, failover.StatusCode)
					var outbound map[string]any
					require.NoError(t, json.Unmarshal(capture.lastBody, &outbound))
					require.Equal(t, model, outbound["model"])
					require.Equal(t, "max", outbound["reasoning"].(map[string]any)["effort"])
					items := outbound["input"].([]any)
					require.Len(t, items, len(input))
					for index, original := range input {
						before := original.(map[string]any)
						after := items[index].(map[string]any)
						require.Equal(t, before["type"], after["type"])
						require.Equal(t, before["call_id"], after["call_id"], "%s", before["type"])
						require.Equal(t, before["execution"], after["execution"])
						require.NotContains(t, after, "name")
					}
				})
			}
		}
	}
}
