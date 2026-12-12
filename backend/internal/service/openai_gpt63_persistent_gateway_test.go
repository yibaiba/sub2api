//go:build unit

package service

import (
	"context"
	"errors"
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

func TestGPT63OfficialPersistentGatewayCeiling(t *testing.T) {
	for _, route := range []string{"native", "mapped", "passthrough"} {
		for _, action := range []string{ReasoningEffortOverLimitDeny, ReasoningEffortOverLimitDowngrade} {
			t.Run(route+"/"+action, func(t *testing.T) {
				capture := &httpUpstreamRecorder{err: errors.New("capture outbound request")}
				gateway := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: capture}
				account := &Account{
					ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
					Credentials: map[string]any{"api_key": "sk-test", "base_url": "https://api.openai.com/v1"},
					Extra:       map[string]any{"openai_passthrough": route == "passthrough"},
				}
				body := gpt63OfficialPersistentPolicyBody("both")
				if route == "mapped" {
					account.Credentials["model_mapping"] = map[string]any{"public": "gpt-6.3-astra"}
					body = []byte(strings.Replace(string(body), `"gpt-6.3-astra"`, `"public"`, 1))
				}
				ctx := context.WithValue(context.Background(), ctxkey.Group, &Group{
					ID: 1, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true,
					MaxReasoningEffort: "high", MaxReasoningEffortOverLimit: action,
				})
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(string(body))).WithContext(ctx)
				_, err := gateway.Forward(ctx, c, account, body)
				if action == ReasoningEffortOverLimitDeny {
					require.True(t, IsReasoningEffortPolicyDenied(err))
					require.Equal(t, http.StatusForbidden, recorder.Code)
					require.Empty(t, capture.lastBody)
					require.True(t, IsResponseCommitted(c))
					return
				}
				var failover *UpstreamFailoverError
				require.ErrorAs(t, err, &failover)
				require.Equal(t, http.StatusBadGateway, failover.StatusCode)
				require.NotEmpty(t, capture.lastBody)
				require.Equal(t, "gpt-6.3-astra", gjson.GetBytes(capture.lastBody, "model").String())
				for _, path := range []string{"reasoning", "input.1.reasoning"} {
					require.Equal(t, "high", gjson.GetBytes(capture.lastBody, path+".effort").String())
					require.False(t, gjson.GetBytes(capture.lastBody, path+".experimental.persistent").Exists())
				}
			})
		}
	}
}
