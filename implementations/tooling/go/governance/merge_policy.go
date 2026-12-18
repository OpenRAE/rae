package governance

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

const mergePolicyPath = "implementations/tooling/branch-merge-policy.json"
const mergeContextKey = "context"
const mergePolicyShapeRule = "merge-policy-shape"

func mergePolicy(r *repository) []Finding {
	policy, err := mergePolicyObject(r)
	if err != nil {
		return []Finding{finding(mergePolicyShapeRule, err.Error(), mergePolicyPath)}
	}
	version, _ := yamlKey(policy.get("schema_version")).(json.Number)
	if policy == nil || !textKeysWithin(policy, "schema_version", "branches") || len(policy.keys) != 2 || version != "1" {
		return mergePolicyShape()
	}
	branches := object(policy.get("branches"))
	if branches == nil || len(branches.keys) == 0 {
		return mergePolicyShape()
	}
	findings := []Finding{}
	for _, key := range branches.keys {
		findings = append(findings, mergeBranch(r, pythonStr(key), object(branches.get(key)))...)
	}
	sortFindings(findings)
	return slices.CompactFunc(findings, func(a, b Finding) bool {
		return a.RuleID == b.RuleID && a.Message == b.Message && optionalPath(a.Path) == optionalPath(b.Path)
	})
}

func mergePolicyObject(r *repository) (*mapping, error) {
	name, ok := researchRegularPath(r, mergePolicyPath)
	if !ok {
		return nil, policyInputError("missing or unsafe repository artifact " + pythonRepr(mergePolicyPath))
	}
	const limit = 64 * 1024
	data, err := researchBytesWithin(r, name, limit)
	if errors.Is(err, errResearchInputLimit) {
		return nil, policyInputError(fmt.Sprintf("%s exceeds the %d-byte limit", pythonRepr(mergePolicyPath), limit))
	}
	if err != nil {
		return nil, err
	}
	return researchBundleValue(data, mergePolicyPath)
}

func mergePolicyShape() []Finding {
	return []Finding{finding(mergePolicyShapeRule, "policy must declare schema_version 1 and a branch mapping", mergePolicyPath)}
}

func optionalPath(name *string) string {
	if name == nil {
		return ""
	}
	return *name
}

func mergeBranch(r *repository, branch string, rules *mapping) []Finding {
	if rules == nil || len(rules.keys) != 3 || !textKeysWithin(rules, "merge_queue", "strict_status_checks", "required_checks") {
		return []Finding{finding(mergePolicyShapeRule, branch+": malformed branch rules", mergePolicyPath)}
	}
	queue, isQueue := rules.get("merge_queue").(bool)
	strict, isStrict := rules.get("strict_status_checks").(bool)
	checks, isChecks := rules.get("required_checks").([]any)
	if !isQueue || !isStrict || !isChecks || len(checks) == 0 {
		return []Finding{finding(mergePolicyShapeRule, branch+": malformed branch rules", mergePolicyPath)}
	}
	findings := []Finding{}
	if !queue && !strict {
		findings = append(findings, finding("merge-policy-strict", branch+": strict status checks may be off only on a branch that uses the merge queue", mergePolicyPath))
	}
	seen := map[string]bool{}
	duplicate := false
	for _, raw := range checks {
		check := object(raw)
		context := pythonStr(orEmpty(check).get(mergeContextKey))
		duplicate = duplicate || seen[context]
		seen[context] = true
		findings = append(findings, mergeProducer(r, branch, check, queue)...)
	}
	if duplicate {
		findings = append(findings, finding(mergePolicyShapeRule, branch+": duplicate required context", mergePolicyPath))
	}
	return findings
}

func mergeProducer(r *repository, branch string, check *mapping, queue bool) []Finding {
	kind := mergeProducerKind(check)
	if kind == "" {
		return []Finding{finding(mergePolicyShapeRule, branch+": malformed required check", mergePolicyPath)}
	}
	context := pythonStr(check.get(mergeContextKey))
	if kind == "app" {
		if !queue {
			return nil
		}
		return []Finding{finding("merge-policy-merge-group", branch+": required context "+pythonRepr(context)+" needs a workflow producer that runs on merge groups", mergePolicyPath)}
	}
	name, jobName := pythonStr(check.get("workflow")), pythonStr(check.get("job"))
	if !strings.HasPrefix(name, ".github/workflows/") || !slices.Contains([]string{".yml", ".yaml"}, path.Ext(name)) {
		return []Finding{finding("merge-policy-producer", "producer must be a repository workflow", mergePolicyPath)}
	}
	workflows, _, findings := workflowDocuments(r, []string{name})
	workflow := workflows[name]
	if workflow == nil {
		return findings
	}
	job := object(orEmpty(object(workflow.get("jobs"))).get(jobName))
	if job == nil {
		findings = append(findings, finding("merge-policy-producer", branch+": producer job "+pythonRepr(jobName)+" of "+pythonRepr(context)+" does not exist", name))
	}
	if queue && (!everyMergeGroup(workflow) || !jobAdmitsMergeGroup(orEmpty(job))) {
		findings = append(findings, finding("merge-policy-merge-group", branch+": producer of required context "+pythonRepr(context)+" does not run on every merge group", name))
	}
	return findings
}

func jobAdmitsMergeGroup(job *mapping) bool {
	if !job.has("if") {
		return true
	}
	condition, ok := job.get("if").(string)
	if !ok {
		return false
	}
	condition = strings.TrimSpace(condition)
	if strings.HasPrefix(condition, "${{") && strings.HasSuffix(condition, "}}") {
		condition = strings.TrimSpace(condition[3 : len(condition)-2])
	}
	return condition == "always()"
}

func mergeProducerKind(check *mapping) string {
	if check == nil {
		return ""
	}
	for _, fields := range [][]string{{mergeContextKey, "app"}, {mergeContextKey, "workflow", "job"}} {
		if len(check.keys) != len(fields) || !textKeysWithin(check, fields...) {
			continue
		}
		valid := true
		for _, key := range fields {
			value, ok := check.get(key).(string)
			valid = valid && ok && value != ""
		}
		if valid {
			return fields[1]
		}
	}
	return ""
}

func everyMergeGroup(workflow *mapping) bool {
	triggers := triggerValue(workflow, newMapping())
	if !slices.Contains(triggerEvents(triggers), "merge_group") {
		return false
	}
	config := orEmpty(object(orEmpty(object(triggers)).get("merge_group")))
	if !textKeysWithin(config, "types") {
		return false
	}
	if !config.has("types") {
		return true
	}
	types, ok := config.get("types").([]any)
	return ok && slices.ContainsFunc(types, func(item any) bool { return item == "checks_requested" })
}
