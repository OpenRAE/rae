package governance

import (
	"bytes"
	"context"
	"slices"
	"unicode/utf8"
)

const toolingPolicyCheck = "tooling-artifact-policy"

// toolingArtifactPolicy evaluates the closed development-artifact policy
// and the consumer license inventory without acquisition.
func (c *checker) toolingArtifactPolicy(ctx context.Context, r *repository) (Report, error) {
	documents, findings, err := loadToolingDocuments(r)
	if err != nil {
		return Report{}, err
	}
	paths, ok := trackedPaths(ctx, r)
	if !ok {
		findings = append(findings, finding("tooling-git-scan", "tracked repository paths could not be enumerated", ""))
	}
	findings = append(findings, lockArtifactFindings(r, documents)...)
	findings = append(findings, workflowFindings(r, paths)...)
	findings = append(findings, selectorFindings(r, documents)...)
	findings = append(findings, containerFindings(r, documents)...)
	findings = append(findings, licenseFindings(r)...)
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	return finish(uniqueFindings(findings)), nil
}

// trackedPaths returns the index view of repository paths.
func trackedPaths(ctx context.Context, r *repository) ([]string, bool) {
	output, err := r.git(ctx, "", "ls-files", "-z")
	if err != nil || !utf8.Valid(output) {
		return nil, false
	}
	paths := []string{}
	for part := range bytes.SplitSeq(output, []byte{0}) {
		if len(part) > 0 {
			paths = append(paths, string(part))
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths), true
}

// uniqueFindings removes equal findings and sorts by path, rule and message.
func uniqueFindings(findings []Finding) []Finding {
	sortFindings(findings)
	return slices.CompactFunc(findings, func(a, b Finding) bool {
		return a.RuleID == b.RuleID && a.Message == b.Message && findingPath(a) == findingPath(b) && (a.Path == nil) == (b.Path == nil)
	})
}

func findingPath(f Finding) string {
	if f.Path == nil {
		return ""
	}
	return *f.Path
}
