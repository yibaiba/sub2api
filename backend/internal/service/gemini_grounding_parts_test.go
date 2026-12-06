//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGeminiGroundingBufferedCitationsFollowSourcePart(t *testing.T) {
	const payload = `{"candidates":[{"content":{"parts":[{"text":"Hidden thought","thought":true},{"text":"Uncited introduction."},{"inlineData":{"mimeType":"image/png","data":"aGVsbG8="}},{"text":"引用文"}]},"finishReason":"STOP","groundingMetadata":{"groundingChunks":[{"web":{"uri":"https://example.com/source","title":"Source"}}],"groundingSupports":[{"segment":{"partIndex":3,"startIndex":0,"endIndex":9,"text":"引用文"},"groundingChunkIndices":[0]}]}}]}`
	var upstream map[string]any
	require.NoError(t, json.Unmarshal([]byte(payload), &upstream))
	response, _, err := geminiResponseToResponses(upstream, "gemini-test", []byte(payload), nil)
	require.NoError(t, err)
	var parts []apicompat.ResponsesContentPart
	for _, item := range response.Output {
		parts = append(parts, item.Content...)
	}
	require.Len(t, parts, 3)
	require.Empty(t, parts[0].Annotations)
	require.Empty(t, parts[1].Annotations)
	require.Len(t, parts[2].Annotations, 1)
	require.Equal(t, 0, parts[2].Annotations[0].StartIndex)
	require.Equal(t, 3, parts[2].Annotations[0].EndIndex)
	chat := apicompat.ResponsesToChatCompletions(response, "gemini-test")
	require.Len(t, chat.Choices[0].Message.Annotations, 1)
	annotation := chat.Choices[0].Message.Annotations[0].URLCitation
	require.NotNil(t, annotation)
	var content string
	require.NoError(t, json.Unmarshal(chat.Choices[0].Message.Content, &content))
	prefix, _, found := strings.Cut(content, "引用文")
	require.True(t, found)
	require.Equal(t, utf8.RuneCountInString(prefix), annotation.StartIndex)
	require.Equal(t, 3, annotation.EndIndex-annotation.StartIndex)
	message, _ := convertGeminiToClaudeMessage(upstream, "gemini-test", []byte(payload), true)
	messageJSON, err := json.Marshal(message)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(messageJSON, `content.#(text=="Uncited introduction.").citations`).Exists())
	require.Len(t, gjson.GetBytes(messageJSON, `content.#(text=="引用文").citations`).Array(), 1)
}

func TestGeminiGroundingKeepsEqualSegmentsInDifferentParts(t *testing.T) {
	const payload = `{"candidates":[{"content":{"parts":[{"text":"same"},{"text":"same"}]},"groundingMetadata":{"groundingChunks":[{"web":{"uri":"https://example.com/source"}}],"groundingSupports":[{"segment":{"partIndex":0,"startIndex":0,"endIndex":4,"text":"same"},"groundingChunkIndices":[0]},{"segment":{"partIndex":1,"startIndex":0,"endIndex":4,"text":"same"},"groundingChunkIndices":[0]}]}}]}`
	var upstream map[string]any
	require.NoError(t, json.Unmarshal([]byte(payload), &upstream))
	info := extractGeminiGroundingMetadata(upstream)
	require.Len(t, info.Citations, 2)
	response, _, err := geminiResponseToResponses(upstream, "gemini-test", []byte(payload), nil)
	require.NoError(t, err)
	var citedParts int
	for _, item := range response.Output {
		for _, part := range item.Content {
			if len(part.Annotations) == 1 {
				citedParts++
			}
		}
	}
	require.Equal(t, 2, citedParts)
}

func TestGeminiGroundingBufferedEndpointsPreservePartOffsets(t *testing.T) {
	const payload = `{"candidates":[{"content":{"parts":[{"text":"Preface."},{"text":"正文"}]},"finishReason":"STOP","groundingMetadata":{"groundingChunks":[{"web":{"uri":"https://example.com/source"}}],"groundingSupports":[{"segment":{"partIndex":1,"startIndex":0,"endIndex":6},"groundingChunkIndices":[0]}]}}]}`
	for _, endpoint := range []string{"/v1/responses", "/v1/chat/completions"} {
		t.Run(endpoint, func(t *testing.T) {
			upstream := &gemini5MDFixUpstreamStub{respond: func(_ int, _ *http.Request, _ []byte) *http.Response {
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}
			}}
			svc := newGemini5MDTestService(upstream, nil)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			body := []byte(`{"model":"gemini-test","input":"hi","messages":[{"role":"user","content":"hi"}],"store":false}`)
			c.Request = httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(string(body)))
			if endpoint == "/v1/responses" {
				_, err := svc.ForwardAsResponses(context.Background(), c, newGemini5MDTestAccount(), body)
				require.NoError(t, err)
				require.Empty(t, gjson.Get(rec.Body.String(), "output.1.content.0.annotations").Array())
				require.Equal(t, int64(2), gjson.Get(rec.Body.String(), "output.1.content.1.annotations.0.end_index").Int())
			} else {
				_, err := svc.ForwardAsChatCompletions(context.Background(), c, newGemini5MDTestAccount(), body)
				require.NoError(t, err)
				require.Equal(t, int64(8), gjson.Get(rec.Body.String(), "choices.0.message.annotations.0.url_citation.start_index").Int())
				require.Equal(t, int64(10), gjson.Get(rec.Body.String(), "choices.0.message.annotations.0.url_citation.end_index").Int())
			}
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		})
	}
}
