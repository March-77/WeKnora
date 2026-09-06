package chat

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestDeepSeekCloudNonThinkingWireContract(t *testing.T) {
	c := newOutboundChat(t, "deepseek", "deepseek-v4-flash", nil)
	for _, stream := range []bool{false, true} {
		body, _, raw, err := c.buildOutbound(context.Background(), []Message{{Role: "user", Content: "hello"}}, &ChatOptions{Thinking: ptrBool(false), Temperature: 0, MaxTokens: 256, MaxCompletionTokens: 256}, stream)
		require.NoError(t, err)
		require.True(t, raw)
		data, err := json.Marshal(body)
		require.NoError(t, err)
		var wire map[string]any
		require.NoError(t, json.Unmarshal(data, &wire))
		require.Equal(t, map[string]any{"type": "disabled"}, wire["thinking"])
		require.Contains(t, wire, "temperature")
		require.Equal(t, float64(0), wire["temperature"])
		require.Equal(t, float64(256), wire["max_tokens"])
		require.NotContains(t, wire, "max_completion_tokens")
	}
}

func TestUnreportedChatUsageRemainsUnknown(t *testing.T) {
	event := modelcall.Event{Usage: modelcall.Usage{Source: modelcall.UsageSourceUnknown}}
	applyChatUsage(&event, &types.TokenUsage{UsageUnreported: true})
	require.Equal(t, modelcall.UsageSourceUnknown, event.Usage.Source)
}
