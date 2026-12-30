package core

import (
	"fmt"
	"strings"
)

// CapabilityID is a dot-namespaced capability identifier.
// Capability = "what this component can do", NOT "what data it produces".
//
// Examples:
//
//	"tracking"               = generic tracking capability
//	"tracking.byte"          = ByteTrack variant
//	"tracking.botsort"       = BoT-SORT variant
//	"speed_estimation"       = generic speed estimation
//	"speed_estimation.world" = world-coordinate variant
//	"speed_estimation.pixel" = pixel-coordinate variant
//	"depth_estimation"       = depth estimation
//
// Convention:
//   - Top-level: "tracking" = generic capability
//   - Namespaced: "tracking.byte" = specific implementation variant
//   - Requires matching: "tracking" matches any "tracking.*" provider.
//   - Provides matching: "tracking.byte" satisfies both "tracking" and "tracking.byte" requires.
type CapabilityID string

// Matches checks if this capability satisfies the required capability.
// "tracking.byte" satisfies "tracking" and "tracking.byte"
// "tracking" satisfies "tracking" only
func (c CapabilityID) Matches(required CapabilityID) bool {
	if c == required {
		return true
	}
	if strings.HasPrefix(string(c), string(required)+".") {
		return true
	}
	return false
}

// ParseCapabilityID validates and normalizes a capability ID string.
func ParseCapabilityID(s string) (CapabilityID, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return "", fmt.Errorf("capability ID must not be empty")
	}
	for _, ch := range s {
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_') {
			return "", fmt.Errorf("capability ID %q contains invalid character %q", s, string(ch))
		}
	}
	return CapabilityID(s), nil
}
