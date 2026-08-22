package plugin

import (
	"errors"
	"testing"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/stretchr/testify/require"
)

type sdkTestSyncSender struct {
	events []*pluginv1.SyncEvent
	fail   bool
}

func (s *sdkTestSyncSender) Send(event *pluginv1.SyncEvent) error {
	if s.fail {
		return errors.New("send failed")
	}
	s.events = append(s.events, event)
	return nil
}

func TestSyncEmitterOwnsStrictSequenceAndCheckpointBoundary(t *testing.T) {
	sender := &sdkTestSyncSender{}
	emitter, err := NewSyncEmitter(sender)
	require.NoError(t, err)
	input := &pluginv1.FetchedItem{ExternalId: "one"}
	sequence, err := emitter.EmitItem(input)
	require.NoError(t, err)
	require.Equal(t, uint64(1), sequence)
	require.Zero(t, input.GetSequence(), "emitter must not mutate caller payload")
	_, err = emitter.EmitItem(&pluginv1.FetchedItem{ExternalId: "two"})
	require.NoError(t, err)
	through, err := emitter.EmitCheckpoint([]byte(`{"tree_sha":"abc"}`), "tree-abc")
	require.NoError(t, err)
	require.Equal(t, uint64(2), through)
	checkpoint := sender.events[2].GetCheckpoint()
	require.Equal(t, uint64(2), checkpoint.GetThroughSequence())
	require.Equal(t, "tree-abc", checkpoint.GetBatchId())
	_, err = emitter.EmitCheckpoint([]byte(`{}`), "duplicate")
	require.ErrorIs(t, err, ErrCheckpointNotAdvanced)
}

func TestSyncEmitterFailedSendDoesNotAdvanceSequence(t *testing.T) {
	sender := &sdkTestSyncSender{fail: true}
	emitter, err := NewSyncEmitter(sender)
	require.NoError(t, err)
	_, err = emitter.EmitItem(&pluginv1.FetchedItem{ExternalId: "one"})
	require.Error(t, err)
	require.Zero(t, emitter.LastSequence())
	sender.fail = false
	sequence, err := emitter.EmitItem(&pluginv1.FetchedItem{ExternalId: "one"})
	require.NoError(t, err)
	require.Equal(t, uint64(1), sequence)
}
