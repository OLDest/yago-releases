package main

// credentialKey keeps each provider's credentials separate while preserving existing storage keys.
func credentialKey(device, provider string) string {
	switch provider {
	case "mts", "musify", "zvuk", "subsonic":
		return device + ":" + provider
	}
	return device
}
