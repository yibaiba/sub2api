package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type panickingReader struct{}

func (panickingReader) Read([]byte) (int, error) {
	panic("test SSE reader panic")
}

func TestOpenAIStreamReaderRecoversPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name        string
		firstOutput int
	}{
		{name: "default async path"},
		{name: "guarded first-output path", firstOutput: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{
				MaxLineSize:                     defaultMaxLineSize,
				StreamDataIntervalTimeout:       1,
				OpenAIFirstOutputTimeoutSeconds: tc.firstOutput,
			}}}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(panickingReader{})}
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
			start := time.Now()
			_, err := svc.handleStreamingResponse(c.Request.Context(), resp, c, account, start, "model", "model")
			require.Error(t, err)
			require.ErrorIs(t, err, errOpenAISSEPanic)
			var failover *UpstreamFailoverError
			require.NotErrorAs(t, err, &failover, "a reader panic is not an upstream account failure")
			require.Empty(t, rec.Body.String())
		})
	}
}

func TestOpenAIStreamReaderPanicAfterTerminalPreservesUsage(t *testing.T) {
	for _, tc := range []struct {
		name        string
		firstOutput int
	}{
		{name: "default async path"},
		{name: "guarded first-output path", firstOutput: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{
				MaxLineSize: defaultMaxLineSize, StreamDataIntervalTimeout: 1,
				OpenAIFirstOutputTimeoutSeconds: tc.firstOutput,
			}}}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			const terminal = "data: " + `{"type":"response.completed","response":{"id":"resp_before_panic","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"completed before panic"}]}],"usage":{"input_tokens":3,"output_tokens":4}}}` + "\n\n"
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(io.MultiReader(strings.NewReader(terminal), panickingReader{}))}
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
			result, err := svc.handleStreamingResponse(c.Request.Context(), resp, c, account, time.Now(), "model", "model")
			require.NoError(t, err)
			require.NotNil(t, result)
			require.NotNil(t, result.usage)
			require.Equal(t, 3, result.usage.InputTokens)
			require.Equal(t, 4, result.usage.OutputTokens)
			require.Contains(t, rec.Body.String(), "resp_before_panic")
			require.Contains(t, rec.Body.String(), "completed before panic")
		})
	}
}
