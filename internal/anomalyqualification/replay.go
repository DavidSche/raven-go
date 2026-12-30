// Package anomalyqualification contains the production replay aggregation
// contract for Scenario Qualification Profile v1. It converts immutable
// ground-truth and runtime replay records into Result v1 metrics; it never
// changes thresholds or declares a scenario qualified by itself.
package anomalyqualification

import (
	"errors"
	"fmt"
	"regexp"
)

const (
	ReplayManifestSchema = "anomaly-qualification-replay-manifest-v1"
	ReplayEvidenceSchema = "anomaly-qualification-replay-evidence-v2"
)

var replaySHA256Pattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func BuildProductionReplayResult(
	profile *Profile,
	profileSHA256 string,
	manifest *ReplayManifest,
	groundTruth []GroundTruthFrame,
	runtimeFrames []RuntimeFrame,
	qualificationSHA256 string,
	runtimeFramesSHA256 string,
) (*Result, *ReplayEvidence, error) {
	if profile == nil {
		return nil, nil, errors.New("qualification profile is required")
	}
	if manifest == nil {
		return nil, nil, errors.New("replay manifest is required")
	}
	if err := profile.Validate(); err != nil {
		return nil, nil, err
	}
	if err := manifest.Validate(); err != nil {
		return nil, nil, err
	}
	if manifest.ProfileVersion != profile.ProfileVersion {
		return nil, nil, fmt.Errorf("manifest profile_version %q does not match profile %q", manifest.ProfileVersion, profile.ProfileVersion)
	}
	if manifest.ProfileSHA256 != profileSHA256 {
		return nil, nil, fmt.Errorf("manifest profile_sha256 %q does not match profile %q", manifest.ProfileSHA256, profileSHA256)
	}
	if manifest.DataSplit.QualificationFingerprint != qualificationSHA256 {
		return nil, nil, fmt.Errorf("qualification fingerprint %q does not match ground-truth input %q", manifest.DataSplit.QualificationFingerprint, qualificationSHA256)
	}
	if !replaySHA256Pattern.MatchString(runtimeFramesSHA256) {
		return nil, nil, fmt.Errorf("runtime_frames_sha256 must be sha256:<64 lowercase hex characters>, got %q", runtimeFramesSHA256)
	}
	if profile.Identity != nil {
		identityMatches := map[string]string{
			"model_artifact_hash":        manifest.ModelArtifactHash,
			"threshold_version":          manifest.ThresholdVersion,
			"region_policy_version":      manifest.RegionPolicyVersion,
			"decision_policy_version":    manifest.DecisionPolicyVersion,
			"roi_policy_hash":            manifest.ROIPolicyHash,
			"calibration_context_sha256": manifest.CalibrationContextSHA256,
		}
		identityExpected := map[string]string{
			"model_artifact_hash":        profile.Identity.ModelArtifactHash,
			"threshold_version":          profile.Identity.ThresholdVersion,
			"region_policy_version":      profile.Identity.RegionPolicyVersion,
			"decision_policy_version":    profile.Identity.DecisionPolicyVersion,
			"roi_policy_hash":            profile.Identity.ROIPolicyHash,
			"calibration_context_sha256": profile.Identity.CalibrationContextSHA256,
		}
		for name, actual := range identityMatches {
			if actual != identityExpected[name] {
				return nil, nil, fmt.Errorf("manifest %s %q does not match profile identity %q", name, actual, identityExpected[name])
			}
		}
	}
	if err := validateReplayInputs(groundTruth, runtimeFrames); err != nil {
		return nil, nil, err
	}

	result, evidence, err := aggregateReplay(profile, profileSHA256, manifest, groundTruth, runtimeFrames, qualificationSHA256, runtimeFramesSHA256)
	if err != nil {
		return nil, nil, err
	}
	if err := result.Validate(); err != nil {
		return nil, nil, fmt.Errorf("aggregated qualification result is invalid: %w", err)
	}
	return result, evidence, nil
}
