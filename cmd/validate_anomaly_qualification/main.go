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
	flags := flag.NewFlagSet("validate_anomaly_qualification", flag.ContinueOnError)
	flags.SetOutput(stderr)
	profilePath := flags.String("profile", "", "path to anomaly-qualification-profile-v1 JSON")
	resultPath := flags.String("result", "", "path to anomaly-qualification-result-v1 JSON")
	outputPath := flags.String("output", "", "path to write anomaly-qualification-report-v1 JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *profilePath == "" || *resultPath == "" || *outputPath == "" {
		flags.Usage()
		return 2
	}

	profile, profileSHA256, err := anomalyqualification.LoadProfileFile(*profilePath)
	if err != nil {
		fmt.Fprintf(stderr, "load profile: %v\n", err)
		return 2
	}
	result, err := anomalyqualification.LoadResultFile(*resultPath)
	if err != nil {
		fmt.Fprintf(stderr, "load result: %v\n", err)
		return 2
	}

	report, err := profile.Evaluate(result, profileSHA256)
	if err != nil {
		fmt.Fprintf(stderr, "evaluate qualification: %v\n", err)
		return 2
	}

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "encode report: %v\n", err)
		return 2
	}
	data = append(data, '\n')
	if err := os.WriteFile(*outputPath, data, 0o600); err != nil {
		fmt.Fprintf(stderr, "write report: %v\n", err)
		return 2
	}

	fmt.Fprintf(stdout, "%s profile=%s report=%s\n", report.Status, profile.ProfileVersion, *outputPath)
	if report.Status != "PASS" {
		for _, reason := range report.FailureReasons {
			fmt.Fprintln(stderr, "FAIL:", reason)
		}
		return 1
	}
	return 0
}
