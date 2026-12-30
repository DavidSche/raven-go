package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/DavidSche/raven-go/internal/scenario"
)

// 发版构建时由 -ldflags "-X main.version=... -X main.commit=... -X main.buildDate=..." 注入
// （见 scripts/build.sh / scripts/build.ps1）
//
//nolint:unused // 仅经 ldflags -X 注入的构建信息，代码内无引用
var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

var placeholderPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_.]*)\}`)

func extractRefs(data []byte) map[string]bool {
	refs := make(map[string]bool)
	for _, m := range placeholderPattern.FindAllSubmatch(data, -1) {
		if len(m) > 1 {
			refs[string(m[1])] = true
		}
	}
	return refs
}

func main() {
	dir := "scene_packages"
	if _, err := os.Stat(dir); err != nil {
		fmt.Fprintf(os.Stderr, "scene_packages not found: %v\n", err)
		os.Exit(1)
	}

	var manifests []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && d.Name() == "manifest.json" {
			manifests = append(manifests, path)
		}
		return nil
	})
	sort.Strings(manifests)

	total, ok, warn, fail := 0, 0, 0, 0
	for _, mpath := range manifests {
		total++
		data, err := os.ReadFile(mpath)
		if err != nil {
			fmt.Printf("FAIL  %-60s read error: %v\n", mpath, err)
			fail++
			continue
		}

		// Parse with ManifestV2 first to detect schema_version, then fall back to v1
		var probe struct {
			SchemaVersion string `json:"schema_version"`
			PkgID         string `json:"pkg_id"`
			Name          string `json:"name"`
			Version       string `json:"version"`
		}
		if err := json.Unmarshal(data, &probe); err != nil {
			fmt.Printf("FAIL  %-60s JSON parse: %v\n", mpath, err)
			fail++
			continue
		}

		issues := []string{}

		// Required fields
		if probe.SchemaVersion == "" {
			issues = append(issues, "missing schema_version")
		} else if probe.SchemaVersion != "1.0" && probe.SchemaVersion != "2.0" {
			issues = append(issues, fmt.Sprintf("unsupported schema_version=%s", probe.SchemaVersion))
		}
		if probe.PkgID == "" {
			issues = append(issues, "missing pkg_id")
		}
		if probe.Name == "" {
			issues = append(issues, "missing name")
		}
		if probe.Version == "" {
			issues = append(issues, "missing version")
		}

		// Parse to v1 Manifest for contract checks
		var m scenario.Manifest
		if err := json.Unmarshal(data, &m); err != nil {
			issues = append(issues, fmt.Sprintf("manifest struct parse: %v", err))
		} else {
			// required_channels validation
			if len(m.RequiredChannels) == 0 {
				issues = append(issues, "required_channels empty")
			} else {
				hasPrimary := false
				for _, ch := range m.RequiredChannels {
					if ch.Key == "" {
						issues = append(issues, "channel missing key")
					}
					if ch.IsPrimary {
						hasPrimary = true
					}
				}
				if !hasPrimary {
					issues = append(issues, "no primary channel")
				}
			}

			// spatial_assets type check
			validTypes := map[string]bool{"polygon": true, "line": true, "shield": true}
			for _, sa := range m.RequiredSpatialAssets {
				if sa.Key == "" {
					issues = append(issues, "spatial_asset missing key")
				}
				if !validTypes[sa.Type] {
					issues = append(issues, fmt.Sprintf("spatial_asset %s invalid type=%s", sa.Key, sa.Type))
				}
			}

			// models check
			for _, mk := range m.RequiredModels {
				if mk.Key == "" {
					issues = append(issues, "model missing key")
				}
				if mk.ModelID == "" {
					issues = append(issues, fmt.Sprintf("model %s missing model_id", mk.Key))
				}
			}

			// placeholder refs vs contracts
			contracts := make(map[string]bool)
			for _, ch := range m.RequiredChannels {
				contracts[ch.Key] = true
			}
			for _, sa := range m.RequiredSpatialAssets {
				contracts[sa.Key] = true
			}
			for _, mk := range m.RequiredModels {
				contracts[mk.Key] = true
			}
			refs := extractRefs(data)
			var undef []string
			for ref := range refs {
				if strings.Contains(ref, ".") {
					continue // namespace ref (dependency)
				}
				if !contracts[ref] {
					undef = append(undef, ref)
				}
			}
			sort.Strings(undef)
			if len(undef) > 0 {
				issues = append(issues, fmt.Sprintf("undefined placeholder refs: %v", undef))
			}

			// rules check
			for _, r := range m.Rules {
				if r.ID == "" {
					issues = append(issues, "rule missing id")
				}
				if r.Trigger.Event == "" {
					issues = append(issues, fmt.Sprintf("rule %s missing trigger.event", r.ID))
				}
			}
		}

		// v2.0 DAG structural validation
		if probe.SchemaVersion == "2.0" {
			var mv2 scenario.ManifestV2
			if err := json.Unmarshal(data, &mv2); err != nil {
				issues = append(issues, fmt.Sprintf("manifest_v2 parse: %v", err))
			} else if err := mv2.Validate(); err != nil {
				issues = append(issues, fmt.Sprintf("dag: %v", err))
			} else if mv2.PipelineDAG != nil {
				// inferencer nodes must declare model_key referencing a defined model
				modelKeys := make(map[string]bool, len(mv2.RequiredModels))
				for _, mk := range mv2.RequiredModels {
					modelKeys[mk.Key] = true
				}
				for _, node := range mv2.PipelineDAG.Nodes {
					if node.Stage != "inferencer" {
						continue
					}
					if node.ModelKey == "" {
						issues = append(issues, fmt.Sprintf("dag node %s: inferencer missing model_key", node.ID))
						continue
					}
					ref := strings.TrimSuffix(strings.TrimPrefix(node.ModelKey, "${"), "}")
					if ref != node.ModelKey && !modelKeys[ref] {
						issues = append(issues, fmt.Sprintf("dag node %s: model_key %s undefined", node.ID, node.ModelKey))
					}
				}
			}
		}

		rel, _ := filepath.Rel(dir, filepath.Dir(mpath))
		if len(issues) == 0 {
			fmt.Printf("OK    %-50s [%s] %s\n", rel, probe.SchemaVersion, probe.Name)
			ok++
		} else {
			// Distinguish warnings (model existence) from hard fails
			hardFail := false
			for _, iss := range issues {
				if strings.Contains(iss, "undefined placeholder") || strings.Contains(iss, "missing") || strings.Contains(iss, "empty") || strings.Contains(iss, "invalid") || strings.Contains(iss, "no primary") {
					hardFail = true
					break
				}
			}
			if hardFail {
				fmt.Printf("FAIL  %-50s -> %s\n", rel, strings.Join(issues, "; "))
				fail++
			} else {
				fmt.Printf("WARN  %-50s -> %s\n", rel, strings.Join(issues, "; "))
				warn++
			}
		}
	}

	fmt.Println()
	fmt.Printf("TOTAL=%d OK=%d WARN=%d FAIL=%d\n", total, ok, warn, fail)
	if fail > 0 {
		os.Exit(1)
	}
}
