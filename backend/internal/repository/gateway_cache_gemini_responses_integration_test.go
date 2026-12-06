//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGatewayCacheGeminiResponsesStateRealRedis(t *testing.T) {
	ctx := context.Background()
	rdb := testRedis(t)
	writer := NewGatewayCache(rdb).(service.GeminiResponsesStateCache)
	reader := NewGatewayCache(rdb).(service.GeminiResponsesStateCache)
	const responseID = "resp_gemini_continuation"
	payload := []byte(`{"user_id":7,"api_key_id":11,"items":[{"type":"message","role":"user","content":"history"}]}`)
	require.NoError(t, writer.SetGeminiResponsesState(ctx, responseID, payload, 0))
	stored, err := rdb.Get(ctx, geminiResponsesStatePrefix+responseID).Bytes()
	require.NoError(t, err)
	require.Equal(t, payload, stored)
	got, err := reader.GetGeminiResponsesState(ctx, responseID)
	require.NoError(t, err)
	require.Equal(t, payload, got)
	ttl, err := rdb.TTL(ctx, geminiResponsesStatePrefix+responseID).Result()
	require.NoError(t, err)
	require.Greater(t, ttl, 23*time.Hour)
	require.LessOrEqual(t, ttl, geminiResponsesStateDefaultTTL)
	require.NoError(t, rdb.Del(ctx, geminiResponsesStatePrefix+responseID).Err())
	_, err = reader.GetGeminiResponsesState(ctx, responseID)
	require.ErrorIs(t, err, service.ErrGeminiResponsesStateNotFound)
}
