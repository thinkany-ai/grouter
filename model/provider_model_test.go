package model

import "testing"

func TestIsValidModelType(t *testing.T) {
	for _, valid := range []string{ModelTypeChat, ModelTypeImage, ModelTypeVideo, ModelTypeAudio, ModelTypeMusic, ModelTypeSearch, ModelTypeFetch, ModelTypeSandbox, ModelTypeBrowser} {
		if !IsValidModelType(valid) {
			t.Errorf("%q should be a valid model type", valid)
		}
	}
	// An empty type is normalized to chat before validation, never accepted here
	for _, invalid := range []string{"", "speech", "sound", "Chat"} {
		if IsValidModelType(invalid) {
			t.Errorf("%q should not be a valid model type", invalid)
		}
	}
}

func TestIsValidBillingMode(t *testing.T) {
	for _, valid := range []string{BillingModeMedia, BillingModeInputCharacters, BillingModeProviderCredits} {
		if !IsValidBillingMode(valid) {
			t.Errorf("%q should be a valid billing mode", valid)
		}
	}
	for _, invalid := range []string{"", "characters", "tokens", "Media"} {
		if IsValidBillingMode(invalid) {
			t.Errorf("%q should not be a valid billing mode", invalid)
		}
	}
}
