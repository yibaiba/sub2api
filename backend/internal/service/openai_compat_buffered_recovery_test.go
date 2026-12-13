//go:build unit

package service

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

const compatBufferedPendingError = "data: {\"type\":\"error\",\"error\":{\"code\":\"transient\",\"message\":\"retrying\"}}\n\n"
const compatBufferedRecovered = "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_recovered\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"recovered\"}]}],\"usage\":{\"input_tokens\":7,\"output_tokens\":3}}}\n\n"

type compatBufferedForwardTestInput struct {
	protocol    string
	accountType string
	stream      string
}

func runCompatBufferedForward(t *testing.T, input compatBufferedForwardTestInput) (*OpenAIForwardResult, *httptest.ResponseRecorder, error) {
	t.Helper()
	c, rec := newNonStreamingFailoverContext(t)
	upstream := &httpUpstreamRecorder{resp: openAIResetRetryStreamResponse("buffered-recovery", io.NopCloser(strings.NewReader(input.stream)))}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	account := newOpenAIResetRetryAccount()
	account.Type = input.accountType
	account.Credentials["api_key"] = "test-api-key"
	var result *OpenAIForwardResult
	var err error
	if input.protocol == "chat" {
		result, err = svc.ForwardAsChatCompletions(c.Request.Context(), c, account, []byte(`{"model":"gpt-6.3-astra","stream":false,"messages":[{"role":"user","content":"hi"}]}`), "", "")
	} else {
		result, err = svc.ForwardAsAnthropic(c.Request.Context(), c, account, []byte(`{"model":"gpt-6.3-astra","stream":false,"max_tokens":32,"messages":[{"role":"user","content":"hi"}]}`), "", "")
	}
	require.Len(t, upstream.bodies, 1, "recovering a terminal must not replay the request")
	return result, rec, err
}

func TestOpenAICompatBufferedRecovery(t *testing.T) {
	for _, protocol := range []string{"chat", "messages"} {
		t.Run(protocol, func(t *testing.T) {
			for _, accountType := range []string{AccountTypeOAuth, AccountTypeSetupToken} {
				t.Run(accountType, func(t *testing.T) {
					for _, end := range []string{compatBufferedRecovered, strings.TrimSpace(compatBufferedRecovered)} {
						result, rec, err := runCompatBufferedForward(t, compatBufferedForwardTestInput{protocol, accountType, compatBufferedPendingError + end})
						require.NoError(t, err, rec.Body.String())
						require.NotNil(t, result)
						require.Equal(t, http.StatusOK, rec.Code)
						require.Contains(t, rec.Body.String(), "recovered")
						require.Equal(t, 7, result.Usage.InputTokens)
						require.Equal(t, 3, result.Usage.OutputTokens)
					}
				})
			}
		})
	}
}

func TestOpenAICompatBufferedPendingErrorDoesNotBecomeSuccess(t *testing.T) {
	for _, protocol := range []string{"chat", "messages"} {
		for _, end := range []string{"", "data: [DONE]\n\n"} {
			result, rec, err := runCompatBufferedForward(t, compatBufferedForwardTestInput{protocol, AccountTypeOAuth, compatBufferedPendingError + end})
			require.ErrorContains(t, err, "retrying")
			require.Nil(t, result)
			require.Equal(t, http.StatusBadGateway, rec.Code)
		}
	}
}

func TestOpenAICompatBufferedAuthoritativeFailure(t *testing.T) {
	failed := "data: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"type\":\"invalid_request_error\",\"code\":\"invalid_prompt\",\"message\":\"Final input rejection\"},\"usage\":{\"input_tokens\":9,\"output_tokens\":1}}}\n\n"
	for _, protocol := range []string{"chat", "messages"} {
		_, rec, err := runCompatBufferedForward(t, compatBufferedForwardTestInput{protocol, AccountTypeOAuth, compatBufferedPendingError + failed})
		require.ErrorContains(t, err, "Final input rejection")
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.NotContains(t, rec.Body.String(), "retrying")
	}
}

func TestOpenAICompatBufferedAPIKeyRetainsBareErrorSemantics(t *testing.T) {
	for _, protocol := range []string{"chat", "messages"} {
		result, rec, err := runCompatBufferedForward(t, compatBufferedForwardTestInput{protocol, AccountTypeAPIKey, compatBufferedPendingError + compatBufferedRecovered})
		require.ErrorContains(t, err, "retrying")
		require.Nil(t, result)
		require.Equal(t, http.StatusBadGateway, rec.Code)
	}
}

func TestOpenAICompatBufferedRetryableErrorStillFailsOver(t *testing.T) {
	stream := "data: {\"type\":\"error\",\"error\":{\"code\":\"server_error\",\"message\":\"temporary processing failure\"}}\n\n"
	for _, protocol := range []string{"chat", "messages"} {
		result, rec, err := runCompatBufferedForward(t, compatBufferedForwardTestInput{protocol, AccountTypeOAuth, stream + compatBufferedRecovered})
		var failover *UpstreamFailoverError
		require.ErrorAs(t, err, &failover)
		require.Nil(t, result)
		require.Empty(t, rec.Body.String())
	}
}

func TestOpenAICompatBufferedPendingErrorReaderBoundaries(t *testing.T) {
	t.Run("idle_timeout", func(t *testing.T) {
		reader := &hangingOpenAISSEAfterTerminal{payload: []byte(compatBufferedPendingError), release: make(chan struct{})}
		t.Cleanup(func() { _ = reader.Close() })
		c, _ := newNonStreamingFailoverContext(t)
		svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{StreamDataIntervalTimeout: 1}}}
		response, _, _, _, eventType, _, err := svc.readOpenAICompatBufferedTerminal(openAIResetRetryStreamResponse("review", reader), c, newOpenAIResetRetryAccount(), "buffered test", "review")
		require.NoError(t, err)
		require.NotNil(t, response)
		require.Equal(t, "failed", response.Status)
		require.Equal(t, "error", eventType)
	})
	t.Run("read_failure", func(t *testing.T) {
		cause := errors.New("upstream read failed")
		reader := &openAIStreamReadThenErrorCloser{reader: strings.NewReader(compatBufferedPendingError), err: cause}
		c, _ := newNonStreamingFailoverContext(t)
		svc := newNonStreamingFailoverService()
		_, _, _, _, _, _, err := svc.readOpenAICompatBufferedTerminal(openAIResetRetryStreamResponse("review", reader), c, newOpenAIResetRetryAccount(), "buffered test", "review")
		require.ErrorIs(t, err, cause)
	})
}
