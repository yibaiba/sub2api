//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestForwardResponses_ChatRefusalRecordsFirstOutput(t *testing.T) {
	body := []byte(`{"model":"gpt-5.4","input":"hello","stream":true}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	frames := "data: " + `{"id":"chatcmpl_refusal","choices":[{"index":0,"delta":{"refusal":"Declined"},"finish_reason":"content_filter"}]}` + "\n\n" +
		"data: " + `{"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":3}}` + "\n\ndata: [DONE]\n\n"
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(frames)),
	}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
	start := time.Now().Add(-time.Second)
	result, err := svc.forwardResponsesViaRawChatCompletions(context.Background(), c, forceChatResponsesFallbackAccount(), body, start)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Contains(t, rec.Body.String(), "event: response.refusal.delta")
	require.Contains(t, rec.Body.String(), `"delta":"Declined"`)
	require.Contains(t, rec.Body.String(), "event: response.incomplete")
	require.Equal(t, 7, result.Usage.InputTokens)
	require.Equal(t, 3, result.Usage.OutputTokens)
	require.NotNil(t, result.FirstTokenMs, "visible refusal is the first output")
	require.GreaterOrEqual(t, *result.FirstTokenMs, int(time.Second.Milliseconds()))
}

func TestChatChunkEmptyRefusalDoesNotStartOutput(t *testing.T) {
	empty := ""
	for _, refusal := range []*string{nil, &empty} {
		chunk := &apicompat.ChatCompletionsChunk{
			Choices: []apicompat.ChatChunkChoice{{Delta: apicompat.ChatDelta{Role: "assistant", Refusal: refusal}}},
		}
		require.False(t, chatChunkStartsResponsesOutput(chunk))
	}
}
