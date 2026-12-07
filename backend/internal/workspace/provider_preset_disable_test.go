package workspace

import "testing"

func TestMergeBuiltinProviderPresetsDropsPinnedChannelsWhenDisabled(t *testing.T) {
	t.Setenv("CANVAS_DISABLE_BUILTIN_CHANNELS", "true")

	config := map[string]any{
		"channels": []any{
			map[string]any{"id": "beefapi", "pinned": true, "name": "BeefAPI"},
			map[string]any{"id": "user-channel", "name": "My channel"},
		},
	}
	merged, err := mergeBuiltinProviderPresets(config)
	if err != nil {
		t.Fatal(err)
	}
	channels, _ := merged["channels"].([]any)
	if len(channels) != 1 {
		t.Fatalf("channels = %#v, want only the user channel", channels)
	}
	channel, _ := channels[0].(map[string]any)
	if channel["id"] != "user-channel" {
		t.Fatalf("kept channel = %#v", channel)
	}
}

func TestMergeBuiltinProviderPresetsKeepsPresetsWhenEnabled(t *testing.T) {
	t.Setenv("CANVAS_DISABLE_BUILTIN_CHANNELS", "")

	merged, err := mergeBuiltinProviderPresets(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	channels, _ := merged["channels"].([]any)
	found := false
	for _, raw := range channels {
		if channel, ok := raw.(map[string]any); ok && channel["id"] == "beefapi" {
			found = true
		}
	}
	if !found {
		t.Fatal("beefapi preset should still be injected when builtins are enabled")
	}
}
