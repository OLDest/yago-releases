package music

import "strings"

// IsLocal identifies device-library tracks, which must never be sent to an online provider.
func IsLocal(id ID) bool { return strings.HasPrefix(string(id), "local-") }
