//go:build unit

package service

import (
	"io"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIFailedEventPreservesErrorCode(t *testing.T) {
	cases := []struct{ name, payload, code string }{
		{"flat", `{"type":"error","code":"invalid_json_schema","param":"text.format","message":"Invalid schema"}`, "invalid_json_schema"},
		{"nested", `{"type":"error","error":{"code":"invalid_prompt","message":"Invalid input"}}`, "invalid_prompt"},
		{"response", `{"type":"error","response":{"error":{"code":"invalid_type","message":"Invalid type"}}}`, "invalid_type"},
		{"missing", `{"type":"error","message":"Request rejected"}`, "upstream_error"},
		{"non_scalar", `{"type":"error","code":{"detail":"not a code"},"message":"Request rejected"}`, "upstream_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("native", func(t *testing.T) {
				recorder := newOpenAIResponseFlushRecorder()
				body := "data: " + tc.payload + "\n\ndata: [DONE]\n\n"
				_, err := runOpenAIResponseFlushTest(recorder, io.NopCloser(strings.NewReader(body)), config.GatewayConfig{})
				require.Error(t, err)
				got, _ := recorder.snapshot()
				var failed []byte
				forEachOpenAISSEFrame(got, func(eventType string, data []byte) {
					if eventType == "response.failed" {
						failed = append([]byte(nil), data...)
					}
				})
				require.NotEmpty(t, failed, got)
				require.Equal(t, tc.code, gjson.GetBytes(failed, "response.error.code").String(), got)
				require.Equal(t, 1, strings.Count(got, `"type":"response.failed"`))
			})
			t.Run("websocket", func(t *testing.T) {
				failed := buildOpenAIWSHTTPBridgeFailedEvent("resp_test", "gpt-6.3-astra", 1700000000, []byte(tc.payload), "")
				require.Equal(t, tc.code, gjson.GetBytes(failed, "response.error.code").String(), string(failed))
				require.Equal(t, "failed", gjson.GetBytes(failed, "response.status").String())
			})
		})
	}
}
