package beefapi

import "testing"

func TestPreserveManagedChannelSkipsWhenBuiltinsDisabled(t *testing.T) {
	t.Setenv("CANVAS_DISABLE_BUILTIN_CHANNELS", "true")

	incoming := map[string]any{"channels": []any{map[string]any{"id": "user-channel"}}}
	existing := map[string]any{"channels": []any{map[string]any{"id": ChannelID, "pinned": true, "apiKey": "old"}}}
	PreserveManagedChannel(incoming, existing, true)

	channels, _ := incoming["channels"].([]any)
	if len(channels) != 1 {
		t.Fatalf("channels = %#v, want the managed channel to stay removed", channels)
	}
	if channel, _ := channels[0].(map[string]any); channel["id"] != "user-channel" {
		t.Fatalf("unexpected channel = %#v", channel)
	}
}
