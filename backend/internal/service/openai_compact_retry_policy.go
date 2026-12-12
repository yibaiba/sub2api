package service

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type openAICompactRetryTarget struct {
	account *Account
	model   string
	client  *gin.Context
}

// A compact retry changes the effective upstream model after ingress policy
// checks. Revalidate that derived target before sending, without remapping effort.
func normalizeOpenAICompactRetryBody(ctx context.Context, body []byte, target openAICompactRetryTarget) ([]byte, error) {
	normalized, err := normalizeGPT63ResponsesRequest(body, target.model)
	if err != nil {
		writeOpenAIResponsesRequestValidationError(target.client, err)
		return body, err
	}
	capped, _, err := enforceOpenAIGPT63PersistentCeilingFromContext(ctx, target.account, target.model, normalized)
	if err != nil {
		if IsReasoningEffortPolicyDenied(err) {
			writeOpenAIReasoningEffortPolicyDeniedResponse(target.client, err)
		}
		return body, err
	}
	return capped, nil
}

func writeOpenAIResponsesRequestValidationError(c *gin.Context, err error) {
	if c == nil || err == nil {
		return
	}
	if StopOpenAICompactSSEKeepaliveCommitted(c) ||
		(c.Writer != nil && c.Writer.Written() && strings.HasPrefix(c.Writer.Header().Get("Content-Type"), "text/event-stream")) {
		MarkResponseCommitted(c)
		writeOpenAICompactSSEFailureMessage(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	if c.Writer != nil {
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}
}
