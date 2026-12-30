package api

import "testing"

func TestMergeIntegrationCredentialConfig_PreservesRedactedSuffixCredentials(t *testing.T) {
	existing := map[string]any{
		"basic_pass":      "raw-basic-pass",
		"turn_credential": "raw-turn-credential",
		"service_apikey":  "raw-service-apikey",
		"model_version":   "1.0.0",
	}
	submitted := map[string]any{
		"basic_pass":      "[REDACTED]",
		"turn_credential": "[REDACTED]",
		"service_apikey":  "[REDACTED]",
		"model_version":   "2.0.0",
	}

	merged := mergeIntegrationCredentialConfig(existing, submitted)

	if merged["basic_pass"] != "raw-basic-pass" {
		t.Fatalf("basic_pass = %v, want existing raw value preserved", merged["basic_pass"])
	}
	if merged["turn_credential"] != "raw-turn-credential" {
		t.Fatalf("turn_credential = %v, want existing raw value preserved", merged["turn_credential"])
	}
	if merged["service_apikey"] != "raw-service-apikey" {
		t.Fatalf("service_apikey = %v, want existing raw value preserved", merged["service_apikey"])
	}
	if merged["model_version"] != "2.0.0" {
		t.Fatalf("model_version = %v, want submitted non-sensitive value", merged["model_version"])
	}
}

func TestSanitizeIntegrationConfig_RedactsSuffixCredentialKeys(t *testing.T) {
	sanitized := sanitizeIntegrationConfig(map[string]any{
		"basic_pass":      "raw-basic-pass",
		"turn_credential": "raw-turn-credential",
		"service_apikey":  "raw-service-apikey",
		"model_version":   "2.0.0",
	})

	for _, key := range []string{"basic_pass", "turn_credential", "service_apikey"} {
		if sanitized[key] != "[REDACTED]" {
			t.Fatalf("%s = %v, want [REDACTED]", key, sanitized[key])
		}
	}
	if sanitized["model_version"] != "2.0.0" {
		t.Fatalf("model_version = %v, want non-sensitive value preserved", sanitized["model_version"])
	}
}
