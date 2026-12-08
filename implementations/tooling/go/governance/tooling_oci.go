package governance

import "strings"

// platformLinuxX8664 is the canonical Linux x86_64 platform.
const platformLinuxX8664 = "linux-x86_64"

// ociPlatformIdentity maps a canonical platform to the OCI platform its
// objects must declare.
var ociPlatformIdentity = map[string][2]string{ //nolint:gochecknoglobals // Fixed reference platform vocabulary.
	platformLinuxX8664: {"amd64", "linux"},
	"linux-arm64":      {archARM64, "linux"},
	"macos-arm64":      {archARM64, "darwin"},
}

// graphBearing reports whether every referenced policy admits a graph. The
// evidence join is conjunctive, so one rejecting policy refuses the graph.
func graphBearing(artifact *mapping, policies map[string]*mapping) bool {
	refs := stringSet(artifact.get("policy_refs"))
	if len(refs) == 0 {
		return false
	}
	for _, ref := range refs {
		if !subsetOf([]string{graphEvidence}, stringSet(policies[ref].get("accepted_evidence"))) {
			return false
		}
	}
	return true
}

func declaresGraph(artifact *mapping) bool {
	for _, platform := range toolingList(artifact.get("platforms")) {
		if object(platform).get("oci_graph") != nil {
			return true
		}
	}
	return false
}

func platformGraphFindings(id string, artifact, platform *mapping, policies map[string]*mapping, denied []string) []Finding {
	graphValue := platform.get("oci_graph")
	platformID := pythonStr(platform.get("platform_id"))
	declared, admitted := graphValue != nil, graphBearing(artifact, policies)
	if admitted && !declared {
		return []Finding{lockFinding("tooling-oci-graph-missing", id+" admits a platform graph but "+platformID+" declares none")}
	}
	if declared && !admitted {
		return []Finding{lockFinding("tooling-oci-graph-unpoliced", id+" declares a platform graph its admission policy does not admit")}
	}
	if !declared {
		return nil
	}
	graph := object(graphValue)
	findings := []Finding{}
	if !publicationEqual(object(graph.get("index")).get("digest"), object(artifact.get("source")).get("release")) {
		findings = append(findings, lockFinding("tooling-oci-index-identity", id+" platform graph does not retain the reviewed index identity"))
	}
	layers := toolingList(graph.get("layers"))
	if len(layers) != len(toolingList(graph.get("diff_ids"))) {
		findings = append(findings, lockFinding("tooling-oci-layer-arity", id+" platform graph does not pair every layer with its uncompressed identity"))
	}
	digests := make([]any, len(layers))
	for i, layer := range layers {
		digests[i] = object(layer).get("digest")
	}
	if repeatsValue(digests) {
		findings = append(findings, lockFinding("tooling-oci-layer-duplicate", id+" platform graph repeats a layer digest"))
	}
	expected, known := ociPlatformIdentity[normalizeArtifactPlatform(platformID)]
	if !known || !publicationEqual([]any{graph.get("architecture"), graph.get("os")}, []any{expected[0], expected[1]}) {
		findings = append(findings, lockFinding("tooling-oci-platform-mismatch", id+" platform graph declares objects for another platform"))
	}
	for _, digest := range bareGraphDigests(graph) {
		if subsetOf([]string{digest}, denied) {
			findings = append(findings, lockFinding("tooling-digest-denied", id+" platform graph uses a denied digest"))
			break
		}
	}
	return findings
}

// repeatsValue reports whether two values are equal under Python equality.
func repeatsValue(values []any) bool {
	for i := range values {
		for j := range i {
			if publicationEqual(values[j], values[i]) {
				return true
			}
		}
	}
	return false
}

func bareGraphDigests(graph *mapping) []string {
	values := []any{}
	for _, name := range []string{"index", "manifest", "config"} {
		values = append(values, object(graph.get(name)).get("digest"))
	}
	for _, layer := range toolingList(graph.get("layers")) {
		values = append(values, object(layer).get("digest"))
	}
	values = append(values, toolingList(graph.get("diff_ids"))...)
	digests := []string{}
	for _, value := range values {
		if text, ok := value.(string); ok {
			digests = append(digests, strings.TrimPrefix(text, "sha256:"))
		}
	}
	return digests
}

// artifactGraphFindings refuses two platforms that select one manifest.
func artifactGraphFindings(id string, platforms []any) []Finding {
	seen := map[string]bool{}
	for _, value := range platforms {
		graph := object(value).get("oci_graph")
		if graph == nil {
			continue
		}
		digest, ok := object(object(graph).get("manifest")).get("digest").(string)
		if !ok {
			continue
		}
		if seen[digest] {
			return []Finding{lockFinding("tooling-oci-manifest-duplicate", id+" selects one platform manifest for more than one platform")}
		}
		seen[digest] = true
	}
	return nil
}
