package service

import (
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type gpt63PersistentCeiling struct {
	maxEffort string
	deny      bool
}

// The public API selects Persistent without an effort value. Apply the same
// configured ceiling as Codex's disabled effort, after ordinary effort mappings.
func applyGPT63OfficialPersistentCeiling(body []byte, model string, policy gpt63PersistentCeiling) ([]byte, bool, error) {
	if policy.maxEffort == "" || openai.GPT63ModelID(model) == "" {
		return body, false, nil
	}
	paths := gpt63OfficialPersistentReasoningPaths(body)
	if len(paths) == 0 {
		return body, false, nil
	}
	if policy.deny {
		return body, false, &ReasoningEffortOverLimitError{Requested: "persistent", Max: policy.maxEffort}
	}
	result := body
	for _, path := range paths {
		next, err := downgradeGPT63OfficialPersistentReasoning(result, path, policy.maxEffort)
		if err != nil {
			return body, false, err
		}
		result = next
	}
	return result, true, nil
}

func gpt63OfficialPersistentReasoningPaths(body []byte) []string {
	view := parseRawJSONView(body)
	var paths []string
	if view.Get("reasoning.experimental.persistent").IsObject() {
		paths = append(paths, "reasoning")
	}
	input := view.Get("input")
	if !input.IsArray() {
		return paths
	}
	index := 0
	input.ForEach(func(_, item gjson.Result) bool {
		if item.Get("type").String() == responsesConfigurationUpdate && item.Get("reasoning.experimental.persistent").IsObject() {
			paths = append(paths, fmt.Sprintf("input.%d.reasoning", index))
		}
		index++
		return true
	})
	return paths
}

func downgradeGPT63OfficialPersistentReasoning(body []byte, path, effort string) ([]byte, error) {
	// Fixed effort and Persistent are mutually exclusive upstream. Preserve other
	// experimental options, summaries, tools and user content when changing modes.
	experimentalPath := path + ".experimental"
	result, err := sjson.DeleteBytes(body, experimentalPath+".persistent")
	if err != nil {
		return body, fmt.Errorf("remove GPT-6.3 Persistent reasoning at %s: %w", path, err)
	}
	if experimental := gjson.GetBytes(result, experimentalPath); experimental.IsObject() && len(experimental.Map()) == 0 {
		result, err = sjson.DeleteBytes(result, experimentalPath)
		if err != nil {
			return body, fmt.Errorf("remove empty GPT-6.3 experimental reasoning at %s: %w", path, err)
		}
	}
	result, err = sjson.SetBytes(result, path+".effort", effort)
	if err != nil {
		return body, fmt.Errorf("set GPT-6.3 Persistent ceiling at %s: %w", path, err)
	}
	return result, nil
}
