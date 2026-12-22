package dto

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParameterMediaRulesInheritAndCanExplicitlyDisable(t *testing.T) {
	config := &ParameterCapabilityConfig{Defaults: map[string]ParameterCapability{"image_url": {Transform: ParameterTransformImage}}, Rules: []ModelParameterCapabilityRule{
		{Selector: ParameterCapabilitySelector{Type: "pattern", Value: "model-*"}, Parameters: map[string]ParameterCapability{"image_url": {OnViolation: "reject"}}},
		{Selector: ParameterCapabilitySelector{Type: "exact", Value: "model-native"}, Parameters: map[string]ParameterCapability{"image_url": {Transform: ParameterTransformNone}}},
	}}
	require.NoError(t, config.Validate())
	assert.Equal(t, ParameterTransformImage, config.Resolve("model-a")["image_url"].Transform)
	assert.False(t, config.HasMediaTransforms("model-native"))
	assert.True(t, config.HasMediaTransforms("model-a"))
}

func TestParameterMediaConfigRejectsUnsafeOrUnknownTransforms(t *testing.T) {
	minimum := 0.0
	for _, tc := range []struct {
		path       string
		capability ParameterCapability
	}{
		{"image_url", ParameterCapability{Transform: "download"}},
		{"image_url", ParameterCapability{Transform: "image_to_svg"}},
		{"image_url", ParameterCapability{AcceptedFormats: []string{"image/png"}}},
		{"image_url", ParameterCapability{Transform: ParameterTransformImage, AcceptedFormats: []string{"image/png"}}},
		{"image_url", ParameterCapability{Transform: "image_to_jpeg", AcceptedFormats: []string{"image/svg+xml"}}},
		{"image_url", ParameterCapability{Transform: "image_to_png", AcceptedFormats: []string{"image/png", "image/png"}}},
		{"n", ParameterCapability{Transform: "image_to_heif"}},
		{"content.*.source", ParameterCapability{Transform: "image_to_png", Media: &MediaCapability{Kind: "video"}}},
		{"max_tokens", ParameterCapability{Transform: ParameterTransformVideo}},
		{"image_url", ParameterCapability{Transform: ParameterTransformImage, Min: &minimum}},
		{"image_url", ParameterCapability{Transform: ParameterTransformImage, AllowedValues: []string{"base64"}}},
	} {
		assert.Error(t, (&ParameterCapabilityConfig{Defaults: map[string]ParameterCapability{tc.path: tc.capability}}).Validate())
	}
}

func TestAcceptedImageFormatsFollowTheSelectedTransform(t *testing.T) {
	cfg := &ParameterCapabilityConfig{
		Defaults: map[string]ParameterCapability{"image_url": {Transform: "image_to_jpeg", AcceptedFormats: []string{"image/jpeg", "image/png", "image/webp"}}},
		Rules: []ModelParameterCapabilityRule{
			{Selector: ParameterCapabilitySelector{Type: "pattern", Value: "model-*"}, Parameters: map[string]ParameterCapability{"image_url": {OnViolation: "reject"}}},
			{Selector: ParameterCapabilitySelector{Type: "exact", Value: "model-png"}, Parameters: map[string]ParameterCapability{"image_url": {Transform: "image_to_png"}}},
			{Selector: ParameterCapabilitySelector{Type: "exact", Value: "model-off"}, Parameters: map[string]ParameterCapability{"image_url": {Transform: "none"}}},
		},
	}
	require.NoError(t, cfg.Validate())
	assert.Equal(t, []string{"image/jpeg", "image/png", "image/webp"}, cfg.Resolve("model-a")["image_url"].AcceptedFormats)
	assert.Empty(t, cfg.Resolve("model-png")["image_url"].AcceptedFormats)
	assert.False(t, cfg.HasMediaTransforms("model-off"))
}
