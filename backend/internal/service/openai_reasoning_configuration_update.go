package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
)

type activeOpenAIReasoningUpdate struct {
	index      int
	effort     string
	persistent bool
}

// Ignore historical settings superseded by a recognized update, but do not let
// empty or unknown values shadow the latest active reasoning configuration.
func latestOpenAIReasoningConfigurationUpdate(body []byte, model string) activeOpenAIReasoningUpdate {
	active := activeOpenAIReasoningUpdate{index: -1}
	input := parseRawJSONView(body).Get("input")
	if !input.IsArray() {
		return active
	}
	gpt63 := openai.GPT63ModelID(model) != ""
	index := 0
	input.ForEach(func(_, item gjson.Result) bool {
		current := index
		index++
		if item.Get("type").String() != responsesConfigurationUpdate {
			return true
		}
		if gpt63 && item.Get("reasoning.experimental.persistent").IsObject() {
			active = activeOpenAIReasoningUpdate{index: current, persistent: true}
			return true
		}
		field := item.Get("reasoning.effort")
		if field.Type != gjson.String {
			return true
		}
		effort := strings.TrimSpace(field.String())
		if normalizeReasoningEffortMappingSource(effort) != "" || isGPT63PersistentEffort(model, effort) {
			active = activeOpenAIReasoningUpdate{index: current, effort: effort}
		}
		return true
	})
	return active
}
