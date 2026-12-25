package main

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

// referenceReplay is the command of the recorded reproduction. The published
// manifest keeps it. It is data, and no tool runs it.
func referenceReplay() []any {
	return texts("uv", "run", "--project", "implementations/python", "--frozen", "python", "-m", "tools.check_participant_opacity_proof")
}

func verifyReproduction(raw any) error {
	expected := proofObject{"command": referenceReplay(), "working_directory": ".", "reproduced_on": "2026-07-31"}
	if !equalProofJSON(expected, raw) {
		return refusal("independent proof reproduction record drifted")
	}
	return nil
}

func verifyToolchain(root string, repo *os.Root, raw any) error {
	toolchain := object(raw)
	if !sameKeys(toolchain, "prover", "version", "archive_url", "archive_sha256", "archive_bytes",
		"acquire_command", "replay_command", "working_directory", "locale", platformBoundary,
		"network", "filesystem", "limits", "tool_sources") {
		return refusal("proof toolchain has an open or incomplete shape")
	}
	selection, err := bindTool(root, isabelleSelection(), true)
	if err != nil {
		return err
	}
	if err := verifyToolIdentity(toolchain, selection); err != nil {
		return err
	}
	expectedAcquire := texts("uv", "run", "--project", "implementations/tooling/python", "--frozen",
		"--no-default-groups", "python", "-m", "tools.isabelle_tool", "acquire")
	if !equalProofJSON(toolchain["acquire_command"], expectedAcquire) ||
		!equalProofJSON(toolchain["replay_command"], referenceReplay()) {
		return refusal("proof toolchain command is not the fixed repository command")
	}
	if !verifyLimits(toolchain["limits"]) {
		return refusal("proof process limits drifted")
	}
	return verifyToolSources(repo, items(toolchain["tool_sources"]))
}

func verifyToolIdentity(toolchain proofObject, selection governance.Selection) error {
	if !slices.ContainsFunc(selection.Locators(), func(locator governance.Locator) bool {
		return toolchain["archive_url"] == locator.URL
	}) {
		return refusal("proof toolchain archive URL is outside the reviewed lock selection")
	}
	raw := selection.Raw()[0]
	expected := map[string]string{
		"prover": "Isabelle/HOL", "version": isabelleHome, "archive_sha256": "sha256:" + raw.SHA256,
		"working_directory": ".", "locale": locale, platformBoundary: platform,
		"network":    "explicit-acquire-only; replay-blocked-by-bubblewrap-network-namespace",
		"filesystem": "allowlisted-runtime-session-and-private-state-only",
	}
	for key, value := range expected {
		if toolchain[key] != value {
			return refusal("proof toolchain pin or execution posture drifted")
		}
	}
	if !equalNumber(toolchain["archive_bytes"], raw.Size) {
		return refusal("proof toolchain pin or execution posture drifted")
	}
	return nil
}

func equalNumber(raw any, expected int64) bool {
	number, ok := raw.(json.Number)
	if ok {
		converted, err := number.Float64()
		return err == nil && converted == float64(expected)
	}
	// The recorded comparison treats true as 1 in an already admitted JSON object.
	return expected == 1 && raw == true
}

func verifyLimits(raw any) bool {
	limits := object(raw)
	expected := map[string]int64{"wall_seconds": 600, "cpu_seconds": 600, "threads": 2,
		"max_output_bytes": modelLimit, "max_file_bytes": 4 << 30, "max_address_space_mib_per_process": 32768,
		"java_max_heap_mib": 2048, "ml_max_heap_mib": 2048}
	if len(limits) != len(expected)+2 ||
		limits["memory_scope"] != "per-process-address-space-and-per-runtime-heaps-not-aggregate-tree" ||
		limits["generated_artifact_retention"] != "none" {
		return false
	}
	for key, value := range expected {
		if !equalNumber(limits[key], value) {
			return false
		}
	}
	return true
}

// legacyProofSources lists the sources of the recorded reproduction in their
// published order. The retired source record binds the ones that left.
func legacyProofSources() []string {
	return []string{
		"tools/check_participant_opacity_proof.py",
		"tools/isabelle_sandbox.py",
		"tools/isabelle_tool.py",
		"tools/bounded_tool_process.py",
		"tools/debian_tree_decoder.py",
		"tools/maintained_client_acquisition.py",
		"tools/tooling_installed_tree.py",
		"tools/tooling_policy_gate.py",
		"tools/verified_tool_installation.py",
		"tools/verified_tree_archive.py",
		"tools/verified_tree_installation.py",
		"tools/verified_tree_manifest.py",
		"tools/verified_tree_validation.py",
		"implementations/tooling/python/pyproject.toml",
		"implementations/tooling/python/uv.lock",
		"implementations/tooling/schemas/admission-policy.schema.json",
		"implementations/tooling/schemas/artifact-lock.schema.json",
		"implementations/tooling/schemas/profiles.schema.json",
		"implementations/tooling/schemas/selector-bindings.schema.json",
		"tools/__init__.py",
		"tools/check_tooling_artifact_policy.py",
		"tools/direct_launch.py",
		"tools/generate_python_closures.py",
		"tools/generate_python_closures_locks.py",
		"tools/policy/checker_cli.py",
		"tools/policy/common.py",
		"tools/python_closure_profiles.py",
		"tools/tooling_artifact_policy_actions.py",
		"tools/tooling_artifact_policy_artifacts.py",
		"tools/tooling_artifact_policy_common.py",
		"tools/tooling_artifact_policy_container.py",
		"tools/tooling_artifact_policy_devcontainer.py",
		"tools/tooling_artifact_policy_discovery.py",
		"tools/tooling_artifact_policy_oci.py",
		"tools/tooling_artifact_policy_python.py",
		"tools/tooling_artifact_policy_python_profiles.py",
		"tools/tooling_artifact_policy_selectors.py",
		"tools/tooling_artifact_selection.py",
		"tools/tooling_oci_selection.py",
	}
}

func verifyToolSources(repo *os.Root, rows []any) error {
	paths := legacyProofSources()
	if len(rows) != len(paths) {
		return refusal("proof tool source set or order is invalid")
	}
	for i, value := range rows {
		row := object(value)
		if !sameKeys(row, "path") || row["path"] != paths[i] {
			return refusal("proof tool source set or order is invalid at entry " + strconv.Itoa(i+1))
		}
		if _, _, retired := governance.RetiredSource(paths[i]); retired {
			continue
		}
		if err := checkReadable(repo, paths[i]); err != nil {
			return err
		}
	}
	return nil
}
