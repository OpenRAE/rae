package sdl

import (
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

const controlContextSource = `name: configured
agents:
  red: {role: red}
  green: {role: green}
control_context_assets:
  two:
    asset_id: privacy-instruction
    asset_version: two
    content:
      artifact_id: instruction-one
      checksum:
        algorithm: sha256
        value: 8b718e2a26e1f7a98dd6e00e2e70a2b63a18ac4a24e8c4bfc48dbfa88e9f15ce
      created_at: '2026-10-26T00:00:00Z'
      description: null
      media_type: text/plain
      role: documentation
      satisfies_refs: []
      sensitivity: restricted
      size_bytes: 34
      source: publisher-reference
      uri: urn:sha256:8b718e2a26e1f7a98dd6e00e2e70a2b63a18ac4a24e8c4bfc48dbfa88e9f15ce
    kind: instruction
    participant_addresses: []
    provenance_refs: [provenance.authoring]
    publication_authority_ref: authorities.publisher
    retention_policy_ref: retention.governed
    role_refs: [red, blue]
    schema_version: participant-control-context-asset/v1
`

func TestControlContextValidatorChecksTheConcreteScenario(t *testing.T) {
	const declaration, digest = "control_context_assets.two", "sha256:91a3f505e362ab0c17db00839dd7476e5b3c8e2185041adcc840431765428b1c"
	pin := admission.ControlContextAssetReference{AssetID: "privacy-instruction", AssetVersion: "two", AssetDigest: digest}
	selection := admission.ControlContextSelection{SlotID: "briefing", DeclarationRef: declaration, AssetRef: pin}
	stale := selection
	stale.AssetRef.AssetDigest = "sha256:" + strings.Repeat("0", 64)
	alias, missing, other := selection, selection, selection
	alias.DeclarationRef, missing.DeclarationRef, other.DeclarationRef = "two", "control_context_assets.none", "agents.red"
	claimed := controlContextSource + "behavior_specifications: {}\n"
	claimed = strings.Replace(claimed, "red: {role: red}", "red: {role: red, control_context: {briefing: {declaration_ref: "+declaration+
		", asset_ref: {asset_id: privacy-instruction, asset_version: two, asset_digest: '"+digest+"'}}}}", 1)
	free := selection
	free.SlotID = "other"
	for _, row := range []struct {
		name, source, participant string
		selection                 admission.ControlContextSelection
		admitted                  bool
	}{
		{"exact reference", controlContextSource, "agents.red", selection, true},
		{"free slot", claimed, "agents.red", free, true},
		{"claimed slot", claimed, "agents.red", selection, false},
		{"unknown participant", controlContextSource, "agents.other", selection, false},
		{"address without its section", controlContextSource, "red", selection, false},
		{"scope", controlContextSource, "agents.green", selection, false},
		{"stale pin", controlContextSource, "agents.red", stale, false},
		{"alias", controlContextSource, "agents.red", alias, false},
		{"missing declaration", controlContextSource, "agents.red", missing, false},
		{"other declaration kind", controlContextSource, "agents.red", other, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			scenario, err := Parse([]byte(row.source), DefaultParseOptions())
			if err != nil {
				t.Fatal(err)
			}
			validator, err := ControlContextOwner{}.ForScenario(t.Context(), scenario)
			if err != nil {
				t.Fatal(err)
			}
			err = validator.ValidateControlContextReference(t.Context(), row.participant, row.selection)
			if (err == nil) != row.admitted {
				t.Fatalf("admitted=%t: %v", err == nil, err)
			}
		})
	}
	if _, err := (ControlContextOwner{}).ForScenario(t.Context(), nil); err == nil {
		t.Fatal("admitted a missing scenario")
	}
}
