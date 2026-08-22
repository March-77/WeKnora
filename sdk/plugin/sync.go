package plugin

import (
	"errors"
	"sync"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"google.golang.org/protobuf/proto"
)

var (
	// ErrNilSyncPayload indicates that an emitter received a nil payload.
	ErrNilSyncPayload = errors.New("sync payload is required")
	// ErrCheckpointNotAdvanced indicates that no successfully sent item exists
	// beyond the previous checkpoint.
	ErrCheckpointNotAdvanced = errors.New("sync checkpoint did not advance")
)

// SyncSender is implemented by both generated PluginService sync streams.
type SyncSender interface {
	Send(*pluginv1.SyncEvent) error
}

// SyncEmitter serializes writes to a sync stream and owns item/checkpoint
// sequencing. It is safe for concurrent use.
type SyncEmitter struct {
	mu             sync.Mutex
	sender         SyncSender
	lastSequence   uint64
	lastCheckpoint uint64
	hasCheckpoint  bool
}

// NewSyncEmitter constructs an emitter for one FullSync or IncrementalSync
// stream. The sender must not be used directly after it is passed here.
func NewSyncEmitter(sender SyncSender) (*SyncEmitter, error) {
	if sender == nil {
		return nil, errors.New("sync sender is required")
	}
	return &SyncEmitter{sender: sender}, nil
}

// EmitItem sends an isolated copy of item with the next sequence, beginning at
// 1. A failed Send does not consume the sequence.
func (e *SyncEmitter) EmitItem(item *pluginv1.FetchedItem) (uint64, error) {
	if item == nil {
		return 0, ErrNilSyncPayload
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	sequence := e.lastSequence + 1
	copyItem := proto.Clone(item).(*pluginv1.FetchedItem)
	copyItem.Sequence = sequence
	event := &pluginv1.SyncEvent{Payload: &pluginv1.SyncEvent_Item{Item: copyItem}}
	if err := e.sender.Send(event); err != nil {
		return 0, err
	}
	e.lastSequence = sequence
	return sequence, nil
}

// EmitCheckpoint sends a cursor aligned to the last successfully sent item.
// Checkpoints must strictly advance; the sole exception is the first empty
// checkpoint, whose through_sequence is zero. A failed Send does not advance
// checkpoint state.
func (e *SyncEmitter) EmitCheckpoint(cursorJSON []byte, batchID string) (uint64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	through := e.lastSequence
	if e.hasCheckpoint && through <= e.lastCheckpoint {
		return 0, ErrCheckpointNotAdvanced
	}
	event := &pluginv1.SyncEvent{Payload: &pluginv1.SyncEvent_Checkpoint{Checkpoint: &pluginv1.SyncCheckpoint{
		CursorJson:      append([]byte(nil), cursorJSON...),
		ThroughSequence: through,
		BatchId:         batchID,
	}}}
	if err := e.sender.Send(event); err != nil {
		return 0, err
	}
	e.lastCheckpoint = through
	e.hasCheckpoint = true
	return through, nil
}

// EmitProgress sends a progress event without changing item sequence state.
func (e *SyncEmitter) EmitProgress(progress *pluginv1.SyncProgress) error {
	if progress == nil {
		return ErrNilSyncPayload
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	copyProgress := proto.Clone(progress).(*pluginv1.SyncProgress)
	return e.sender.Send(&pluginv1.SyncEvent{Payload: &pluginv1.SyncEvent_Progress{Progress: copyProgress}})
}

// EmitWarning sends a warning event without changing item sequence state.
func (e *SyncEmitter) EmitWarning(warning *pluginv1.SyncWarning) error {
	if warning == nil {
		return ErrNilSyncPayload
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	copyWarning := proto.Clone(warning).(*pluginv1.SyncWarning)
	return e.sender.Send(&pluginv1.SyncEvent{Payload: &pluginv1.SyncEvent_Warning{Warning: copyWarning}})
}

// LastSequence is the sequence of the last successfully sent item.
func (e *SyncEmitter) LastSequence() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lastSequence
}
