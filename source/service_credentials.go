package main

// credentialKey keeps each provider's credentials separate while preserving existing storage keys.
func credentialKey(device, provider string) string {
	if provider == "musify" {
		return device + ":musify"
	}
	if provider == "zvuk" {
		return device + ":zvuk"
	}
	return device
}
