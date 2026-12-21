package app

import (
	"testing"

	"infinite-canvas/backend/internal/model"
)

func TestMeaiccVideoImageRolesFollowCreationSemantics(t *testing.T) {
	input := canvasGenerationInput{
		Mode:     "video",
		Config:   providerConfig{InterfaceType: string(model.ChannelInterfaceMeaiccVideo), Model: "cc-sd2.6-720"},
		Metadata: map[string]any{"videoEditOperation": "image_to_video"},
		ReferenceImages: []providerMedia{
			{ID: "first", URL: "https://cdn.example/first.png"},
			{ID: "last", URL: "https://cdn.example/last.png"},
		},
	}
	refs := protocolVideoImageReferences(input)
	if len(refs) != 2 || refs[0].Role != "first_frame" || refs[1].Role != "last_frame" {
		t.Fatalf("双图角色 = %#v，期望 first_frame/last_frame", refs)
	}

	input.ReferenceVideos = []providerMedia{{URL: "https://cdn.example/ref.mp4"}}
	refs = protocolVideoImageReferences(input)
	if len(refs) != 2 || refs[0].Role != "reference_image" || refs[1].Role != "reference_image" {
		t.Fatalf("带参考视频时不应推断首尾帧，实际 = %#v", refs)
	}

	input.ReferenceVideos = nil
	input.Metadata = map[string]any{"videoEditOperation": "reference_to_video"}
	refs = protocolVideoImageReferences(input)
	if len(refs) != 2 || refs[0].Role != "reference_image" || refs[1].Role != "reference_image" {
		t.Fatalf("参考生视频角色 = %#v，期望全部为 reference_image", refs)
	}

	other := canvasGenerationInput{
		Mode:            "video",
		Config:          providerConfig{InterfaceType: string(model.ChannelInterfaceMiniMaxVideo), Model: "MiniMax-H3"},
		Metadata:        map[string]any{"videoEditOperation": "image_to_video"},
		ReferenceImages: []providerMedia{{ID: "single", URL: "https://cdn.example/single.png"}},
	}
	if refs := protocolVideoImageReferences(other); len(refs) != 1 || refs[0].Role != "" {
		t.Fatalf("其他协议的角色推断不应被改动，实际 = %#v", refs)
	}
}
