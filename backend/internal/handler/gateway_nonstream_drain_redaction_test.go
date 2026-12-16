package handler

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNonStreamDrainTrackerRedactsUnbilledError(t *testing.T) {
	reqLog, logs := newDrainObserverLogger()
	c, cancelClient := newDrainTestContext(t)
	defer cancelClient()
	_, tracker, cleanup := newDrainTestHandler(1800).prepareNonStreamDisconnectDrain(c, reqLog, false)
	cancelClient()
	waitDisconnected(t, tracker)
	tracker.noteForward(nil, nil, errors.New("Post https://relay.example/v1/messages?api_key=drain-test-secret: connection reset"))
	cleanup()
	entries := logs.FilterMessage("gateway.nonstream_client_disconnected_unbilled").All()
	require.Len(t, entries, 1)
	msg := entries[0].ContextMap()["error"]
	require.Contains(t, msg, "connection reset")
	require.NotContains(t, msg, "drain-test-secret")
}
