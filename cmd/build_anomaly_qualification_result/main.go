package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/DavidSche/raven-go/internal/anomalyqualification"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("build_anomaly_qualification_result", flag.ContinueOnError)
	flags.SetOutput(stderr)
	profilePath := flags.String("profile", "", "path to anomaly-qualification-profile-v1 JSON")
	manifestPath := flags.String("manifest", "", "path to anomaly-qualification-replay-manifest-v1 JSON")
	groundTruthPath := flags.String("ground-truth", "", "path to ground-truth JSON or JSONL")
	runtimeFramesPath := flags.String("runtime-frames", "", "path to runtime-frame JSON or JSONL")
	outputResultPath := flags.String("output-result", "", "path to write anomaly-qualification-result-v1 JSON")
	outputEvidencePath := flags.String("output-evidence", "", "path to write anomaly-qualification-replay-evidence-v2 JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *profilePath == "" || *manifestPath == "" || *groundTruthPath == "" ||
		*runtimeFramesPath == "" || *outputResultPath == "" || *outputEvidencePath == "" {
		flags.Usage()
		return 2
	}

	profile, profileSHA256, err := anomalyqualification.LoadProfileFile(*profilePath)
	if err != nil {
		fmt.Fprintf(stderr, "load profile: %v\n", err)
		return 2
	}
	manifest, err := anomalyqualification.LoadReplayManifestFile(*manifestPath)
	if err != nil {
		fmt.Fprintf(stderr, "load replay manifest: %v\n", err)
		return 2
	}
	groundTruth, err := anomalyqualification.LoadGroundTruthFile(*groundTruthPath)
	if err != nil {
		fmt.Fprintf(stderr, "load ground truth: %v\n", err)
		return 2
	}
	runtimeFrames, err := anomalyqualification.LoadRuntimeFramesFile(*runtimeFramesPath)
	if err != nil {
		fmt.Fprintf(stderr, "load runtime frames: %v\n", err)
		return 2
	}
	qualificationSHA256, err := anomalyqualification.SHA256File(*groundTruthPath)
	if err != nil {
		fmt.Fprintf(stderr, "hash ground truth: %v\n", err)
		return 2
	}
	runtimeFramesSHA256, err := anomalyqualification.SHA256File(*runtimeFramesPath)
	if err != nil {
		fmt.Fprintf(stderr, "hash runtime frames: %v\n", err)
		return 2
	}

	result, evidence, err := anomalyqualification.BuildProductionReplayResult(
		profile,
		profileSHA256,
		manifest,
		groundTruth,
		runtimeFrames,
		qualificationSHA256,
		runtimeFramesSHA256,
	)
	if err != nil {
		fmt.Fprintf(stderr, "build replay result: %v\n", err)
		return 2
	}
	if err := writeJSONFile(*outputResultPath, result); err != nil {
		fmt.Fprintf(stderr, "write result: %v\n", err)
		return 2
	}
	if err := writeJSONFile(*outputEvidencePath, evidence); err != nil {
		fmt.Fprintf(stderr, "write evidence: %v\n", err)
		return 2
	}

	fmt.Fprintf(stdout, "built result=%s evidence=%s\n", *outputResultPath, *outputEvidencePath)
	return 0
}

func writeJSONFile(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}
