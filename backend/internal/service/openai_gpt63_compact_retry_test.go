//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGPT63CompactRetryHonorsPersistentCeiling(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		for _, action := range []string{ReasoningEffortOverLimitDeny, ReasoningEffortOverLimitDowngrade} {
			for _, reasoning := range []string{`{"effort":"disabled"}`, `{"experimental":{"persistent":{"deadline":"24h"}}}`} {
				t.Run(fmt.Sprintf("passthrough=%t/%s/%s", passthrough, action, reasoning), func(t *testing.T) {
					body := []byte(`{"model":"gpt-6.2-astra","reasoning":` + reasoning + `,"input":[{"role":"user","content":"hi"},{"type":"compaction_trigger"}]}`)
					c := newOpenAICompactFallbackTestContext(t, "/v1/responses")
					MarkOpenAINativeCompactionV2(c)
					ctx := context.WithValue(context.Background(), ctxkey.Group, &Group{
						ID: 1, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true,
						MaxReasoningEffort: "high", MaxReasoningEffortOverLimit: action,
					})
					c.Request = c.Request.WithContext(ctx)
					upstream := &httpUpstreamRecorder{responses: []*http.Response{
						{StatusCode: http.StatusBadRequest, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"context_length_exceeded","message":"maximum context length exceeded"}}`))},
						{StatusCode: http.StatusBadGateway, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"stop after capturing retry"}}`))},
					}}
					gateway := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{OpenAICompactModel: "gpt-6.3-astra"}}, httpUpstream: upstream}
					account := &Account{
						ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
						Credentials: map[string]any{"api_key": "sk-test", "base_url": "https://api.openai.com/v1"},
						Extra:       map[string]any{"openai_passthrough": passthrough},
					}
					_, err := gateway.Forward(ctx, c, account, body)
					if action == ReasoningEffortOverLimitDeny {
						require.True(t, IsReasoningEffortPolicyDenied(err))
						require.Len(t, upstream.requests, 1)
						return
					}
					var failover *UpstreamFailoverError
					require.ErrorAs(t, err, &failover)
					require.Len(t, upstream.requests, 2)
					require.Equal(t, "gpt-6.3-astra", gjson.GetBytes(upstream.lastBody, "model").String())
					require.Equal(t, "high", gjson.GetBytes(upstream.lastBody, "reasoning.effort").String())
					require.False(t, gjson.GetBytes(upstream.lastBody, "reasoning.experimental.persistent").Exists())
				})
			}
		}
	}
}

func TestGPT63CompactRetryValidationErrorResponse(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		if streaming {
			c.Writer.Header().Set("Content-Type", "text/event-stream")
			_, err := c.Writer.WriteString(": keepalive\n\n")
			require.NoError(t, err)
		}
		body := []byte(`{"model":"gpt-6.3-astra","reasoning":{"effort":"none"}}`)
		_, err := normalizeOpenAICompactRetryBody(context.Background(), body, openAICompactRetryTarget{model: "gpt-6.3-astra", client: c})
		require.ErrorContains(t, err, "does not support reasoning effort")
		require.True(t, IsResponseCommitted(c))
		if streaming {
			require.Equal(t, http.StatusOK, c.Writer.Status())
			require.Contains(t, recorder.Body.String(), "event: response.failed")
			require.Contains(t, recorder.Body.String(), "invalid_request_error")
		} else {
			require.Equal(t, http.StatusBadRequest, c.Writer.Status())
			require.True(t, json.Valid(recorder.Body.Bytes()))
		}
	}
}

func TestGPT63CompactRetryWithoutCeilingPreservesPersistent(t *testing.T) {
	body := []byte(`{"model":"gpt-6.3-astra","reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}}`)
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	got, err := normalizeOpenAICompactRetryBody(context.Background(), body, openAICompactRetryTarget{account: account, model: "gpt-6.3-astra"})
	require.NoError(t, err)
	require.True(t, json.Valid(got))
	require.Equal(t, body, got)
}
