package datasource

import "context"

type requestedSyncModeKey struct{}

// RequestedSyncMode carries the host's explicit full/incremental decision to a
// streaming connector. It is needed for resumable full-sync checkpoints: a
// non-nil cursor alone cannot distinguish "resume full" from "incremental".
type RequestedSyncMode string

const (
	RequestedSyncModeFull        RequestedSyncMode = "full"
	RequestedSyncModeIncremental RequestedSyncMode = "incremental"
)

func WithRequestedSyncMode(ctx context.Context, mode RequestedSyncMode) context.Context {
	return context.WithValue(ctx, requestedSyncModeKey{}, mode)
}

func RequestedSyncModeFromContext(ctx context.Context) RequestedSyncMode {
	if ctx == nil {
		return RequestedSyncModeIncremental
	}
	if mode, ok := ctx.Value(requestedSyncModeKey{}).(RequestedSyncMode); ok {
		return mode
	}
	return RequestedSyncModeIncremental
}

// AtomicCheckpointConnector opts into strict host acknowledgements: if ingest
// of any item fails, the stream aborts before a later checkpoint can advance.
// Existing built-in connectors retain their historical partial-sync behavior;
// untrusted KnoraPlug connectors implement this marker.
type AtomicCheckpointConnector interface {
	StreamingConnector
	RequiresAtomicCheckpoints() bool
}
