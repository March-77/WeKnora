package extension

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sliceSyncStream struct {
	events []*pluginv1.SyncEvent
	index  int
	err    error
}

func (s *sliceSyncStream) Recv() (*pluginv1.SyncEvent, error) {
	if s.index < len(s.events) {
		event := s.events[s.index]
		s.index++
		return event, nil
	}
	if s.err != nil {
		return nil, s.err
	}
	return nil, io.EOF
}

type recordingStreamHandler struct {
	items       []types.FetchedItem
	checkpoints []*types.SyncCursor
	emitErr     error
}

func (h *recordingStreamHandler) Emit(_ context.Context, item types.FetchedItem) error {
	if h.emitErr != nil {
		return h.emitErr
	}
	h.items = append(h.items, item)
	return nil
}

func (h *recordingStreamHandler) Checkpoint(_ context.Context, cursor *types.SyncCursor) error {
	h.checkpoints = append(h.checkpoints, cursor)
	return nil
}

func syncItem(sequence uint64, id string, content string) *pluginv1.SyncEvent {
	return &pluginv1.SyncEvent{Payload: &pluginv1.SyncEvent_Item{Item: &pluginv1.FetchedItem{
		Sequence: sequence, ExternalId: id, Content: []byte(content), UpdatedAtUnixMs: time.Now().UnixMilli(),
	}}}
}

func syncCheckpoint(t *testing.T, through uint64) *pluginv1.SyncEvent {
	t.Helper()
	cursor, err := json.Marshal(&types.SyncCursor{ConnectorCursor: map[string]interface{}{"tree": "abc"}})
	require.NoError(t, err)
	return &pluginv1.SyncEvent{Payload: &pluginv1.SyncEvent_Checkpoint{Checkpoint: &pluginv1.SyncCheckpoint{
		ThroughSequence: through, BatchId: "batch-1", CursorJson: cursor,
	}}}
}

func TestConsumeSyncStreamAcknowledgesOnlyAcceptedItems(t *testing.T) {
	stream := &sliceSyncStream{events: []*pluginv1.SyncEvent{
		syncItem(1, "a", "one"), syncItem(2, "b", "two"), syncCheckpoint(t, 2),
	}}
	handler := &recordingStreamHandler{}
	cursor, err := consumeSyncStream(context.Background(), stream, handler, 1<<20)
	require.NoError(t, err)
	require.Len(t, handler.items, 2)
	require.Len(t, handler.checkpoints, 1)
	assert.Equal(t, "abc", cursor.ConnectorCursor["tree"])
}

func TestConsumeSyncStreamRejectsCheckpointAheadOfAcceptedItem(t *testing.T) {
	stream := &sliceSyncStream{events: []*pluginv1.SyncEvent{syncItem(1, "a", "one"), syncCheckpoint(t, 2)}}
	_, err := consumeSyncStream(context.Background(), stream, &recordingStreamHandler{}, 1<<20)
	assert.ErrorContains(t, err, "not durably accepted")
}

func TestConsumeSyncStreamDoesNotCheckpointAfterIngestFailure(t *testing.T) {
	stream := &sliceSyncStream{events: []*pluginv1.SyncEvent{syncItem(1, "a", "one"), syncCheckpoint(t, 1)}}
	handler := &recordingStreamHandler{emitErr: errors.New("storage failed")}
	_, err := consumeSyncStream(context.Background(), stream, handler, 1<<20)
	assert.ErrorContains(t, err, "durably accept")
	assert.Empty(t, handler.checkpoints)
}

func TestConsumeSyncStreamRejectsSequenceGapAndMissingCheckpoint(t *testing.T) {
	_, err := consumeSyncStream(context.Background(), &sliceSyncStream{events: []*pluginv1.SyncEvent{
		syncItem(2, "a", "one"),
	}}, &recordingStreamHandler{}, 1<<20)
	assert.ErrorContains(t, err, "expected 1")

	_, err = consumeSyncStream(context.Background(), &sliceSyncStream{events: []*pluginv1.SyncEvent{
		syncItem(1, "a", "one"),
	}}, &recordingStreamHandler{}, 1<<20)
	assert.ErrorContains(t, err, "without a durable checkpoint")
}

func TestConsumeSyncStreamEnforcesCumulativeOutputLimit(t *testing.T) {
	_, err := consumeSyncStream(context.Background(), &sliceSyncStream{events: []*pluginv1.SyncEvent{
		syncItem(1, "a", "1234567890"), syncCheckpoint(t, 1),
	}}, &recordingStreamHandler{}, 8)
	assert.ErrorContains(t, err, "output exceeded")
}
