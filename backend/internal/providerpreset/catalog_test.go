package providerpreset

import (
	"testing"
	"testing/fstest"
)

func TestBeefAPIPresetIsPinnedWithoutFreezingRemoteModelCatalog(t *testing.T) {
	preset := BeefAPI()
	if preset.ID != "beefapi" {
		t.Fatalf("preset id = %q", preset.ID)
	}
	if preset.DisplayName != "BeefAPI" || preset.BaseURL != "https://enterprise.beefapi.com" {
		t.Fatalf("unexpected BeefAPI identity: %#v", preset)
	}
	if !preset.Pinned || preset.PresetVersion < 1 {
		t.Fatalf("preset must be pinned and versioned: %#v", preset)
	}

	if len(preset.Models) != 0 {
		t.Fatalf("remote BeefAPI catalog must be fetched, got %d hard-coded models", len(preset.Models))
	}
}

func TestCatalogValidationRejectsUnsafeOrAmbiguousPresets(t *testing.T) {
	valid := BeefAPI()
	valid.Models = []ModelProfile{{Model: "test", Capability: "text", Protocol: "chat-completion", CapabilityConfig: []byte(`{"version":1,"text":{"streaming":true}}`)}}
	tests := []struct {
		name   string
		mutate func(*ChannelPreset)
	}{
		{name: "duplicate model", mutate: func(preset *ChannelPreset) { preset.Models = append(preset.Models, preset.Models[0]) }},
		{name: "unknown protocol", mutate: func(preset *ChannelPreset) { preset.Models[0].Protocol = "mystery" }},
		{name: "missing capability", mutate: func(preset *ChannelPreset) { preset.Models[0].Capability = "" }},
		{name: "secret field", mutate: func(preset *ChannelPreset) { preset.Metadata = map[string]any{"apiKey": "must-not-ship"} }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := valid.Clone()
			test.mutate(&candidate)
			if err := Validate(candidate); err == nil {
				t.Fatal("invalid preset was accepted")
			}
		})
	}
}

func TestCatalogSkipsAppleDoubleSidecarFiles(t *testing.T) {
	catalog := fstest.MapFS{
		"catalog/beefapi.v1.json": {
			Data: []byte(`{"id":"beefapi","displayName":"BeefAPI","baseUrl":"https://enterprise.beefapi.com","catalogProtocol":"newapi","presetVersion":1,"pinned":true,"models":[]}`),
		},
		"catalog/._beefapi.v1.json": {Data: []byte{0x00, 0x05, 0x16, 0x07}},
	}

	presets, err := loadCatalog(catalog, "catalog")
	if err != nil {
		t.Fatalf("loadCatalog rejected a catalog with AppleDouble sidecars: %v", err)
	}
	if len(presets) != 1 || presets[0].ID != "beefapi" {
		t.Fatalf("unexpected presets: %#v", presets)
	}
}

func TestBuiltinChannelsCanBeDisabledForBYOKDeployments(t *testing.T) {
	t.Setenv("CANVAS_DISABLE_BUILTIN_CHANNELS", "")
	if len(BuiltinChannels()) == 0 {
		t.Fatal("builtin channels must stay enabled by default")
	}

	t.Setenv("CANVAS_DISABLE_BUILTIN_CHANNELS", "true")
	if got := BuiltinChannels(); len(got) != 0 {
		t.Fatalf("expected no builtin channels, got %d", len(got))
	}
}
