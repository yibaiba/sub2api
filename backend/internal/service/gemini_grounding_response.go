package service

import "github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"

// Gemini segment offsets belong to their source Part, not concatenated text.
// Keep response text-part order while excluding thoughts, tools and image data.
type geminiGroundingTextPart struct {
	text string
	info *geminiGroundingInfo
}

func geminiGroundingTextParts(parts []map[string]any, info *geminiGroundingInfo) []geminiGroundingTextPart {
	citationsByPart := make(map[int][]geminiGroundingCitation)
	for _, citation := range info.Citations {
		citationsByPart[citation.PartIndex] = append(citationsByPart[citation.PartIndex], citation)
	}
	var textParts []geminiGroundingTextPart
	for index, part := range parts {
		text, _ := part["text"].(string)
		if text == "" || isGeminiThoughtPart(part) {
			continue
		}
		var current *geminiGroundingInfo
		if len(info.Citations) == 0 && len(textParts) == 0 {
			// Source-only metadata has no segment ownership; retain its existing
			// first-visible-text placement rather than duplicating it on all parts.
			current = info
		} else if citations := citationsByPart[index]; len(citations) > 0 {
			current = &geminiGroundingInfo{Citations: citations}
		}
		textParts = append(textParts, geminiGroundingTextPart{text: text, info: current})
	}
	return textParts
}

func geminiGroundingContentAnnotations(parts []map[string]any, info *geminiGroundingInfo) [][]apicompat.ResponsesAnnotation {
	var annotations [][]apicompat.ResponsesAnnotation
	for _, part := range geminiGroundingTextParts(parts, info) {
		annotations = append(annotations, geminiGroundingToResponsesAnnotations(part.info, part.text))
	}
	return annotations
}

func geminiGroundingContentCitations(parts []map[string]any, info *geminiGroundingInfo) [][]map[string]any {
	var citations [][]map[string]any
	for _, part := range geminiGroundingTextParts(parts, info) {
		citations = append(citations, geminiGroundingToAnthropicCitations(part.info))
	}
	return citations
}
