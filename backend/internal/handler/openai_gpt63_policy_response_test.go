package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpenAIGPT63PersistentDenialPreservesJSONResponse(t *testing.T) {
	for _, tc := range []struct {
		name, reasoning string
		passthrough     bool
	}{
		{"native Codex", `{"effort":"disabled"}`, false},
		{"passthrough Codex", `{"effort":"disabled"}`, true},
		{"native official API", `{"experimental":{"persistent":{"deadline":"24h"}}}`, false},
		{"passthrough official API", `{"experimental":{"persistent":{"deadline":"24h"}}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gateway := service.NewOpenAIGatewayService(
				nil, nil, nil, nil, nil, nil, nil, &config.Config{},
				nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
			)
			account := &service.Account{
				ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
				Credentials: map[string]any{"api_key": "sk-test", "base_url": "https://api.openai.com/v1"},
				Extra:       map[string]any{"openai_passthrough": tc.passthrough},
			}
			ctx := context.WithValue(context.Background(), ctxkey.Group, &service.Group{
				ID: 1, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true,
				MaxReasoningEffort: "high", MaxReasoningEffortOverLimit: service.ReasoningEffortOverLimitDeny,
			})
			body := []byte(`{"model":"gpt-6.3-astra","reasoning":` + tc.reasoning + `,"input":"hi"}`)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, EndpointResponses, strings.NewReader(string(body))).WithContext(ctx)
			_, err := gateway.Forward(ctx, c, account, body)
			require.True(t, service.IsReasoningEffortPolicyDenied(err))
			require.Equal(t, http.StatusForbidden, recorder.Code)
			before := recorder.Body.String()
			require.True(t, json.Valid([]byte(before)))
			h := &OpenAIGatewayHandler{}
			require.False(t, h.ensureForwardErrorResponse(c, false))
			require.Equal(t, before, recorder.Body.String())
		})
	}
}
