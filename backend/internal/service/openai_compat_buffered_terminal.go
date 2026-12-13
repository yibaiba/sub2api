package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
)

type openAICompatBufferedTerminal struct {
	response  *apicompat.ResponsesResponse
	eventType string
	payload   []byte
}

type openAICompatBufferedTerminalState struct {
	account *Account
	pending openAICompatBufferedTerminal
}

func (s *openAICompatBufferedTerminalState) observe(event *apicompat.ResponsesStreamEvent, payload []byte) openAICompatBufferedTerminal {
	if !isOpenAICompatResponsesTerminalEvent(event.Type) {
		return openAICompatBufferedTerminal{}
	}
	response := openAICompatTerminalResponse(event, payload)
	if response == nil {
		return openAICompatBufferedTerminal{}
	}
	terminal := openAICompatBufferedTerminal{response: response, eventType: event.Type, payload: payload}
	if strings.TrimSpace(event.Type) != "error" || !s.account.IsOpenAIOAuthLike() ||
		openAIStreamErrorEventShouldFailover(payload, extractOpenAISSEErrorMessage(payload)) {
		return terminal
	}
	// Match native OAuth streaming: a non-retryable bare error may precede an
	// authoritative terminal. The reader supplies owned frame bytes and returns
	// this failure at EOF, DONE or its existing idle deadline if no terminal follows.
	s.pending = terminal
	return openAICompatBufferedTerminal{}
}
