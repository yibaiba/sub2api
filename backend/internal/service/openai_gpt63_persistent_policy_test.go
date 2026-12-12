//go:build unit

package service

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGPT63OfficialPersistentPolicy(t *testing.T) {
	for _, location := range []string{"top", "update", "both"} {
		for _, ceiling := range []string{"high", "max"} {
			for _, action := range []string{ReasoningEffortOverLimitDeny, ReasoningEffortOverLimitDowngrade} {
				t.Run(location+"/"+ceiling+"/"+action, func(t *testing.T) {
					body := gpt63OfficialPersistentPolicyBody(location)
					got, changed, err := ApplyOpenAIReasoningEffortPolicy(body, ceiling, nil, action)
					if action == ReasoningEffortOverLimitDeny {
						var denied *ReasoningEffortOverLimitError
						require.ErrorAs(t, err, &denied)
						require.Equal(t, "persistent", denied.Requested)
						require.Equal(t, ceiling, denied.Max)
						require.False(t, changed)
						require.Equal(t, body, got)
						return
					}
					require.NoError(t, err)
					require.True(t, changed)
					for _, path := range []string{"reasoning", "input.1.reasoning"} {
						if !gjson.GetBytes(body, path+".experimental.persistent").Exists() {
							continue
						}
						require.False(t, gjson.GetBytes(got, path+".experimental.persistent").Exists())
						require.Equal(t, ceiling, gjson.GetBytes(got, path+".effort").String())
						require.Equal(t, "auto", gjson.GetBytes(got, path+".summary").String())
						require.True(t, gjson.GetBytes(got, path+".experimental.other.enabled").Bool())
					}
					require.True(t, gjson.GetBytes(got, "background").Bool())
					require.Equal(t, "clock", gjson.GetBytes(got, "tools.0.type").String())
					require.Equal(t, "keep user content", gjson.GetBytes(got, "input.0.reasoning.experimental.persistent").String())
				})
			}
		}
	}
}

func gpt63OfficialPersistentPolicyBody(location string) []byte {
	reasoning := `{"summary":"auto","experimental":{"persistent":{"deadline":"24h"},"other":{"enabled":true}}}`
	top, update := `{}`, `{}`
	if location == "top" || location == "both" {
		top = reasoning
	}
	if location == "update" || location == "both" {
		update = reasoning
	}
	return []byte(fmt.Sprintf(`{"model":"gpt-6.3-astra","background":true,"tools":[{"type":"clock"}],"reasoning":%s,"input":[{"role":"user","content":"hi","reasoning":{"experimental":{"persistent":"keep user content"}}},{"type":"configuration_update","reasoning":%s}]}`, top, update))
}

func TestGPT63OfficialPersistentPolicyPreservesUnboundedAndOtherModels(t *testing.T) {
	for _, model := range []string{"gpt-6.3-astra", "gpt-6.2-astra", "custom-model"} {
		for _, ceiling := range []string{"", "high"} {
			if model == "gpt-6.3-astra" && ceiling != "" {
				continue
			}
			body := []byte(fmt.Sprintf(`{"model":%q,"reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}}`, model))
			got, changed, err := ApplyOpenAIReasoningEffortPolicy(body, ceiling, nil, ReasoningEffortOverLimitDeny)
			require.NoError(t, err)
			require.False(t, changed)
			require.Equal(t, body, got)
		}
	}
}

func TestGPT63OfficialPersistentPolicyEscapesAndDoesNotRemapCeiling(t *testing.T) {
	body := []byte(`{"model":"openai/gpt-6.3-astra-2026-12-11","reas\u006fning":{"experimental":{"persistent":{"deadline":"24h"}}},"input":[{"type":"configuration\u005fupdate","reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}}]}`)
	got, changed, err := ApplyOpenAIReasoningEffortPolicy(body, "high", []ReasoningEffortMapping{{From: "high", To: "low"}}, ReasoningEffortOverLimitDowngrade)
	require.NoError(t, err)
	require.True(t, changed)
	for _, path := range []string{"reasoning", "input.0.reasoning"} {
		require.Equal(t, "high", gjson.GetBytes(got, path+".effort").String())
		require.False(t, gjson.GetBytes(got, path+".experimental").Exists())
	}
	_, changed, err = ApplyOpenAIReasoningEffortPolicy(got, "high", nil, ReasoningEffortOverLimitDowngrade)
	require.NoError(t, err)
	require.False(t, changed)
}

func TestGPT63OfficialPersistentWSEffectiveModelCeiling(t *testing.T) {
	body := []byte(`{"type":"response.create","previous_response_id":"resp_previous","reasoning":{"experimental":{"persistent":{"deadline":"24h"}}},"input":"next"}`)
	hooks := &OpenAIWSIngressHooks{MaxReasoningEffort: "high", MaxReasoningEffortOverLimit: ReasoningEffortOverLimitDeny}
	got, err := enforceOpenAIWSGPT63PersistentCeiling(body, "gpt-6.3-astra", hooks)
	require.True(t, IsReasoningEffortPolicyDenied(err))
	require.Equal(t, body, got)
	hooks.MaxReasoningEffortOverLimit = ReasoningEffortOverLimitDowngrade
	got, err = enforceOpenAIWSGPT63PersistentCeiling(body, "gpt-6.3-astra", hooks)
	require.NoError(t, err)
	require.Equal(t, "high", gjson.GetBytes(got, "reasoning.effort").String())
	require.False(t, gjson.GetBytes(got, "reasoning.experimental").Exists())
	require.Equal(t, "resp_previous", gjson.GetBytes(got, "previous_response_id").String())
}

func TestGPT63OfficialPersistentPolicyPreservesNonPersistentFields(t *testing.T) {
	for _, reasoning := range []string{
		`{}`,
		`{"summary":"auto"}`,
		`{"effort":"low"}`,
		`{"experimental":{"other":true}}`,
		`{"experimental":{"persistent":null}}`,
	} {
		body := []byte(`{"model":"gpt-6.3-astra","reasoning":` + reasoning + `}`)
		got, changed, err := ApplyOpenAIReasoningEffortPolicy(body, "high", nil, ReasoningEffortOverLimitDeny)
		require.NoError(t, err)
		require.False(t, changed)
		require.Equal(t, body, got)
	}
}

func TestGPT63PersistentPolicyUsesLatestRecognizedConfiguration(t *testing.T) {
	const persistent = `{"type":"configuration_update","reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}}`
	const low = `{"type":"configuration_update","reasoning":{"effort":"low"}}`
	const disabled = `{"type":"configuration_update","reasoning":{"effort":"disabled"}}`
	for _, tc := range []struct {
		name, input, denied string
		active              int
	}{
		{"superseded official", persistent + `,` + low, "", -1},
		{"latest official", disabled + `,` + persistent, "persistent", 1},
		{"latest Codex", persistent + `,` + disabled, "disabled", 1},
		{"empty update", persistent + `,{"type":"configuration_update","reasoning":{}}`, "persistent", 0},
		{"unknown effort", persistent + `,{"type":"configuration_update","reasoning":{"effort":"bogus"}}`, "persistent", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"model":"gpt-6.3-astra","input":[` + tc.input + `]}`)
			got, changed, err := ApplyOpenAIReasoningEffortPolicy(body, "high", nil, ReasoningEffortOverLimitDeny)
			require.Equal(t, body, got)
			require.False(t, changed)
			if tc.denied == "" {
				require.NoError(t, err)
				return
			}
			var denied *ReasoningEffortOverLimitError
			require.ErrorAs(t, err, &denied)
			require.Equal(t, tc.denied, denied.Requested)
			got, changed, err = ApplyOpenAIReasoningEffortPolicy(body, "high", nil, ReasoningEffortOverLimitDowngrade)
			require.NoError(t, err)
			require.True(t, changed)
			for index, original := range gjson.GetBytes(body, "input").Array() {
				path := fmt.Sprintf("input.%d", index)
				if index != tc.active {
					require.Equal(t, original.Raw, gjson.GetBytes(got, path).Raw)
					continue
				}
				require.Equal(t, "high", gjson.GetBytes(got, path+".reasoning.effort").String())
				require.False(t, gjson.GetBytes(got, path+".reasoning.experimental.persistent").Exists())
			}
		})
	}
}
