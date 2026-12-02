//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestContentModerationCleanCacheInvalidatesSubMicroThresholdChange(t *testing.T) {
	cfg := defaultContentModerationConfig()
	cfg.Thresholds["violence"] = 0.5000004
	scores := map[string]float64{"violence": 0.5000003}
	flagged, _, _ := evaluateModerationScores(scores, cfg.Thresholds)
	require.False(t, flagged)

	digest := computeModerationEvalDigest(cfg)
	svc := &ContentModerationService{}
	hash := (ContentModerationInput{Text: "borderline input"}).Hash()
	svc.storeCleanInputCache(hash, digest)
	require.True(t, svc.lookupCleanInputCache(hash, digest))

	// Both thresholds previously serialized to 0.500000, keeping stale allows.
	cfg.Thresholds["violence"] = 0.5000002
	flagged, _, _ = evaluateModerationScores(scores, cfg.Thresholds)
	require.True(t, flagged)
	updatedDigest := computeModerationEvalDigest(cfg)
	require.NotEqual(t, digest, updatedDigest)
	require.False(t, svc.lookupCleanInputCache(hash, updatedDigest))
}
