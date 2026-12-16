package service

import (
	"bytes"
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
	return reasoningUpdateFilter{gpt63: openai.GPT63ModelID(model) != ""}.latest(body)
}

// Requested usage retains the client's raw choice, including unknown values.
// Policy and forwarded usage must instead agree on the last recognized update.
type reasoningUpdateFilter struct {
	gpt63     bool
	requested bool
}

func hasGPT63Candidate(models []string) bool {
	for _, model := range models {
		if openai.GPT63ModelID(model) != "" {
			return true
		}
	}
	return false
}

func requestedUsageOverride(body []byte, models []string) string {
	filter := reasoningUpdateFilter{gpt63: hasGPT63Candidate(models), requested: true}
	return filter.usageOverride(body)
}

func (f reasoningUpdateFilter) accepts(effort string) bool {
	return effort != "" && (f.requested || normalizeReasoningEffortMappingSource(effort) != "" ||
		(f.gpt63 && strings.EqualFold(effort, persistentUsageWireEffort)))
}

func (f reasoningUpdateFilter) latest(body []byte) activeOpenAIReasoningUpdate {
	active := activeOpenAIReasoningUpdate{index: -1}
	input := parseRawJSONView(body).Get("input")
	if !input.IsArray() {
		return active
	}
	index := 0
	input.ForEach(func(_, item gjson.Result) bool {
		current := index
		index++
		if item.Get("type").String() != responsesConfigurationUpdate {
			return true
		}
		if f.gpt63 && item.Get("reasoning.experimental.persistent").IsObject() {
			active = activeOpenAIReasoningUpdate{index: current, persistent: true}
			return true
		}
		field := item.Get("reasoning.effort")
		if field.Type != gjson.String {
			return true
		}
		effort := strings.TrimSpace(field.String())
		if f.accepts(effort) {
			active = activeOpenAIReasoningUpdate{index: current, effort: effort}
		}
		return true
	})
	return active
}

// For usage only, represent an official Persistent object like its Codex
// equivalent. Never insert this value into the request or policy input.
const persistentUsageWireEffort = "disabled"

func (f reasoningUpdateFilter) usageOverride(body []byte) string {
	escaped := JSONMayEscapePlainASCII(body)
	mayBePersistent := escaped || ((f.gpt63 || f.requested) && bytes.Contains(body, []byte("persistent")))
	if mayBePersistent && f.requested && !f.gpt63 {
		f.gpt63 = openai.GPT63ModelID(parseRawJSONView(body).Get("model").String()) != ""
	}
	if escaped || bytes.Contains(body, []byte(responsesConfigurationUpdate)) {
		active := f.latest(body)
		if active.persistent {
			return persistentUsageWireEffort
		}
		if active.index >= 0 {
			return active.effort
		}
	}
	if f.gpt63 && mayBePersistent && parseRawJSONView(body).Get("reasoning.experimental.persistent").IsObject() {
		return persistentUsageWireEffort
	}
	return ""
}

func (f reasoningUpdateFilter) mapUsageOverride(body map[string]any) string {
	items, _ := body["input"].([]any)
	for i := len(items) - 1; i >= 0; i-- {
		item, _ := items[i].(map[string]any)
		if item["type"] != responsesConfigurationUpdate {
			continue
		}
		if f.gpt63 && hasOfficialPersistentObject(item) {
			return persistentUsageWireEffort
		}
		reasoning, _ := item["reasoning"].(map[string]any)
		raw, _ := reasoning["effort"].(string)
		if effort := strings.TrimSpace(raw); f.accepts(effort) {
			return effort
		}
	}
	if f.gpt63 && hasOfficialPersistentObject(body) {
		return persistentUsageWireEffort
	}
	return ""
}

func hasOfficialPersistentObject(item map[string]any) bool {
	reasoning, _ := item["reasoning"].(map[string]any)
	experimental, _ := reasoning["experimental"].(map[string]any)
	_, ok := experimental["persistent"].(map[string]any)
	return ok
}
