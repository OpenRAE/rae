package governance

import "github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"

func (b *specificationBundle) validateSourceIdentity() {
	b.findings = append(b.findings, researchSourceIdentityFindings(b.snapshot, b.snapshotPath)...)
}

func researchSourceIdentityFindings(snapshot *mapping, path string) []Finding {
	var findings []Finding
	raw, err := publicationJSON(snapshot.get("source_state"))
	if err != nil || !researchcapture.RecordedSourceValid(raw) {
		findings = append(findings, finding("research-evidence-source-state", "capture source identity is invalid or differs from current code", path))
	}
	state := object(snapshot.get("source_state"))
	if state == nil || !dslSame(state.get("base_revision"), snapshot.get("raes_revision")) {
		findings = append(findings, finding("research-evidence-source-state", "base revision must join source identity", path))
	}
	return findings
}
