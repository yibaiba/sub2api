//go:build unit

package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func parameterValidationEvent(t *testing.T, param, eventType string) []byte {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"type": eventType,
		"error": map[string]string{
			"type": "invalid_request_error", "code": "unknown_parameter",
			"param": param, "message": fmt.Sprintf("Unknown parameter: %q.", param),
		},
	})
	require.NoError(t, err)
	return payload
}

func TestOpenAIClientErrorParameterWords(t *testing.T) {
	for _, param := range []string{"temporary", "authentication", "model_not_found", "rate_limit", "server_error"} {
		t.Run(param, func(t *testing.T) {
			payload := parameterValidationEvent(t, param, "error")
			message := extractOpenAISSEErrorMessage(payload)
			require.True(t, isOpenAIStreamDeterministicClientError(payload, message))
			require.Equal(t, http.StatusBadRequest, openAIStreamFailedEventSemanticStatus(payload, message))
			require.False(t, openAIStreamErrorEventShouldFailover(payload, message))
			require.False(t, openAIStreamFailedEventShouldFailover(payload, message))
		})
	}
}

func TestOpenAIClientErrorParameterWordsProviderEvidence(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(fmt.Sprintf("status_%d", status), func(t *testing.T) {
			payload, err := sjson.SetBytes(parameterValidationEvent(t, "temporary", "error"), "error.status", status)
			require.NoError(t, err)
			require.False(t, isOpenAIStreamParameterValidationError(payload))
			require.False(t, isOpenAIStreamDeterministicClientError(payload, extractOpenAISSEErrorMessage(payload)))
		})
	}
	for _, errType := range []string{"authentication_error", "permission_error", "rate_limit_error", "server_error", "SERVER_ERROR"} {
		t.Run(errType, func(t *testing.T) {
			payload, err := sjson.SetBytes(parameterValidationEvent(t, "temporary", "error"), "error.type", errType)
			require.NoError(t, err)
			require.False(t, isOpenAIStreamParameterValidationError(payload))
			require.False(t, isOpenAIStreamDeterministicClientError(payload, extractOpenAISSEErrorMessage(payload)))
		})
	}
}

func TestOpenAIClientErrorParameterWordsSSE(t *testing.T) {
	for _, eventType := range []string{"error", "response.failed"} {
		for _, passthrough := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/passthrough=%t", eventType, passthrough), func(t *testing.T) {
				payload := parameterValidationEvent(t, "rate_limit", eventType)
				c, rec := newNonStreamingFailoverContext(t)
				svc := newNonStreamingFailoverService()
				body := sseTerminalBody(eventType, string(payload))
				var err error
				if passthrough {
					_, err = svc.handlePassthroughSSEToJSON(openaiNonStreamingPassthroughInput{
						response: newNonStreamingSSEResponse(), client: c,
						account: newNonStreamingFailoverAccount(), body: body,
						originalModel: "model", mappedModel: "model",
					})
				} else {
					_, err = svc.handleSSEToJSON(newNonStreamingSSEResponse(), c, newNonStreamingFailoverAccount(), body, "model", "model")
				}
				require.Error(t, err)
				var failover *UpstreamFailoverError
				require.False(t, errors.As(err, &failover))
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.True(t, IsOpsRequestScopedError(c))
				require.Equal(t, "unknown_parameter", gjson.Get(rec.Body.String(), "error.code").String())
				require.Equal(t, "rate_limit", gjson.Get(rec.Body.String(), "error.param").String())
			})
		}
	}
}
