package governance

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	keyRunsOn          = "runs-on"
	canonicalWorkflow  = ".github/workflows/canonical-verification.yml"
	ggshieldWorkflow   = ".github/workflows/secret-scan.yml"
	ggshieldCredential = "${{ secrets.GITGUARDIAN_API_KEY }}" // #nosec G101 -- A GitHub Actions expression that names a secret; it holds no credential.
	ggshieldImage      = "docker://gitguardian/ggshield@"
	phaseEWorkflow     = ".github/workflows/ground-control-phase-e.yml"
	phaseECredential   = "${{ secrets.GROUND_CONTROL_READ_TOKEN }}" // #nosec G101 -- A GitHub Actions expression that names a secret; it holds no credential.
	queueLabelWorkflow = ".github/workflows/merge-queue-removed.yml"
	ruleActionScan     = "tooling-action-scan"
	ruleActionPerms    = "tooling-action-permissions"
	ruleActionCreds    = "tooling-action-credentials"
	ruleActionPin      = "tooling-action-pin"
	checkoutAction     = "actions/checkout"
	pullRequestClosed  = "closed"
)

// A specific credential boundary, not a general Actions expression interpreter.
const sonarGuard = `inputs.sonar-enabled
&& ((github.event_name == 'push'
&& (github.ref == 'refs/heads/main' || github.ref == 'refs/heads/dev'))
|| github.event_name == 'merge_group'
|| (github.event_name == 'pull_request'
&& github.event.pull_request.head.repo.full_name == github.repository
&& github.actor != 'dependabot[bot]'))`

var (
	actionPinPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@[0-9a-f]{40}$`)
	imagePinPattern  = regexp.MustCompile(`^[^` + pythonSpaceClass + `@]+@sha256:[0-9a-f]{64}$`)
	// go install or go run with a module version resolves outside the reviewed
	// go.sum (ADR-106). The leading word boundary is checked separately.
	goVersionedRun = regexp.MustCompile(`go[` + pythonSpaceClass + `]+(?:-C[` + pythonSpaceClass + `]+[^` + pythonSpaceClass +
		`]+[` + pythonSpaceClass + `]+)?(?:install|run)[` + pythonSpaceClass + `][^\n;&|]*@`)
	secretWord = regexp.MustCompile(`(?i)secrets`)
	// Events that run code or data from an unmerged change; a merge group
	// contains the queued pull requests before they merge (#2026).
	untrustedEvents = []string{"pull_request", "pull_request_target", "workflow_call", "merge_group"} //nolint:gochecknoglobals // Fixed reference event vocabulary.
)

type codeQLStep struct {
	action string
	with   map[string]any
}

var codeQLSteps = []codeQLStep{ //nolint:gochecknoglobals // Fixed reviewed CodeQL step sequence.
	{checkoutAction, map[string]any{"persist-credentials": false}},
	{"github/codeql-action/init", map[string]any{"languages": "${{ matrix.language }}", "build-mode": "none"}},
	{"github/codeql-action/analyze", map[string]any{"category": "/language:${{ matrix.language }}"}},
}

// workflowFindings checks pins and credential boundaries of tracked workflows.
func workflowFindings(r *repository, paths []string) []Finding {
	workflows, order, findings := workflowDocuments(r, paths)
	for _, name := range order {
		findings = append(findings, workflowFileFindings(name, workflows[name], workflows)...)
	}
	return findings
}

func workflowDocuments(r *repository, paths []string) (map[string]*mapping, []string, []Finding) {
	workflows := map[string]*mapping{}
	order := []string{}
	findings := []Finding{}
	for _, name := range paths {
		if !strings.HasPrefix(name, ".github/workflows/") || !slices.Contains([]string{".yml", ".yaml"}, pythonSuffix(name)) {
			continue
		}
		text, ok := toolingText(r, name)
		if !ok || secretPath(name) {
			findings = append(findings, finding(ruleActionScan, "workflow policy input could not be read safely", name))
			continue
		}
		value, err := closedWorkflowYAML([]byte(text))
		if err != nil {
			findings = append(findings, finding(ruleActionScan, "workflow policy input could not be parsed safely", name))
			continue
		}
		document := object(value)
		if document == nil {
			findings = append(findings, finding(ruleActionScan, "workflow policy input must be a mapping", name))
			continue
		}
		workflows[name] = document
		order = append(order, name)
	}
	return workflows, order, findings
}

// pythonSuffix returns the suffix of the final component, as pathlib does:
// a leading dot does not start a suffix.
func pythonSuffix(name string) string {
	base := path.Base(name)
	index := strings.LastIndex(base, ".")
	if index <= 0 || index == len(base)-1 {
		return ""
	}
	return base[index:]
}

// triggerValue returns the "on" entry, which YAML 1.1 also spells as True.
func triggerValue(workflow *mapping, fallback any) any {
	if workflow.has("on") {
		return workflow.get("on")
	}
	if workflow.has(true) {
		return workflow.get(true)
	}
	return fallback
}

func workflowFileFindings(name string, workflow *mapping, workflows map[string]*mapping) []Finding {
	findings := []Finding{}
	triggers := triggerValue(workflow, newMapping())
	events := triggerEvents(triggers)
	untrusted := intersects(events, untrustedEvents)
	if object(workflow.get("permissions")) == nil {
		findings = append(findings, finding(ruleActionPerms, "workflow must declare scoped permissions", name))
	}
	jobs := orEmpty(object(workflow.get("jobs")))
	for _, key := range jobs.keys {
		job := object(jobs.get(key))
		if job == nil {
			job = newMapping()
		}
		jobName := pythonStr(key)
		permissions := lookup(job, "permissions", workflow.get("permissions"))
		protected := !slices.Contains(events, "pull_request_target") && actionCondition(job.get("if")) == "github.ref == 'refs/heads/main'"
		findings = append(findings, permissionFindings(name, permissions, untrusted && !protected,
			mergedIssueBoundary(triggers, job), queueLabelBoundary(name, jobName, job, triggers), codeQLBoundary(name, jobName, job, events))...)
		findings = append(findings, credentialFindings(name, jobName, job, workflow, workflows, untrusted && !protected)...)
		findings = append(findings, jobInputFindings(name, job, workflows)...)
	}
	return findings
}

// triggerEvents returns the event names. A mapping names its keys and a list
// its items; an entry that is not text names no event.
func triggerEvents(triggers any) []string {
	values := []any{triggers}
	if m := object(triggers); m != nil {
		values = m.keys
	} else if items, ok := triggers.([]any); ok {
		values = items
	}
	events := []string{}
	for _, value := range values {
		if text, ok := value.(string); ok {
			events = append(events, text)
		}
	}
	return events
}

// actionCondition normalizes an "if" expression. A value that is not text
// cannot equal a reviewed condition.
func actionCondition(value any) string {
	if !truth(value) {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return "\x00" + pythonRepr(value)
	}
	text = strings.TrimSuffix(strings.TrimPrefix(text, "${{"), "}}")
	return strings.Join(strings.FieldsFunc(text, pythonWhitespace), " ")
}

// secretExpressions collects text values that contain an expression naming secrets.
func secretExpressions(value any) []string {
	found := map[string]bool{}
	pending := []any{value}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		switch v := current.(type) {
		case string:
			if strings.Contains(v, "${{") && containsSecretWord(v) {
				found[v] = true
			}
		case *mapping:
			for _, key := range v.keys {
				pending = append(pending, v.get(key))
			}
		case []any:
			pending = append(pending, v...)
		}
	}
	result := []string{}
	for text := range found {
		result = append(result, text)
	}
	slices.Sort(result)
	return result
}

// pythonSpaceClass is the character class of Python's Unicode \s.
const pythonSpaceClass = `\p{Z}\t\n\v\f\r\x1c-\x1f\x85`

// containsSecretWord matches \bsecrets\b with Unicode word boundaries and
// case folding, as Python's str patterns do.
func containsSecretWord(text string) bool {
	return searchWithBoundary(secretWord, text, true)
}

// searchWithBoundary runs a leftmost search where the match must start, and
// optionally end, at a Python Unicode word boundary.
func searchWithBoundary(pattern *regexp.Regexp, text string, trailing bool) bool {
	for start := 0; start <= len(text); {
		location := pattern.FindStringIndex(text[start:])
		if location == nil {
			return false
		}
		begin, end := start+location[0], start+location[1]
		before, _ := utf8.DecodeLastRuneInString(text[:begin])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if (begin == 0 || !pythonWord(before)) && (!trailing || end == len(text) || !pythonWord(after)) {
			return true
		}
		_, width := utf8.DecodeRuneInString(text[begin:])
		start = begin + max(width, 1)
	}
	return false
}

func onlySecrets(value any, expected ...string) bool {
	return slices.Equal(secretExpressions(value), expected)
}

func textKeysWithin(m *mapping, allowed ...string) bool {
	for _, key := range m.keys {
		name, ok := key.(string)
		if !ok || !slices.Contains(allowed, name) {
			return false
		}
	}
	return true
}

func mappingOf(pairs ...string) *mapping {
	result := newMapping()
	for i := 0; i+1 < len(pairs); i += 2 {
		result.set(pairs[i], pairs[i+1])
	}
	return result
}

func sonarBoundary(name, jobName string, job *mapping, workflows map[string]*mapping) bool {
	target := object(lookup(object(object(workflows[canonicalWorkflow]).get("jobs")), "sonar", newMapping()))
	guarded := actionCondition(target.get("if")) == actionCondition(sonarGuard)
	if name == canonicalWorkflow && jobName == "sonar" {
		return guarded && onlySecrets(job, "${{ secrets.sonar_token }}")
	}
	return name == ".github/workflows/ci.yml" && jobName == "canonical" && guarded &&
		job.get("uses") == "./"+canonicalWorkflow &&
		publicationEqual(job.get("secrets"), mappingOf("sonar_token", "${{ secrets.SONAR_TOKEN }}")) &&
		onlySecrets(job, "${{ secrets.SONAR_TOKEN }}")
}

func jobSteps(job *mapping) []*mapping {
	steps := []*mapping{}
	for _, value := range toolingList(job.get("steps")) {
		step := object(value)
		if step == nil {
			step = newMapping()
		}
		steps = append(steps, step)
	}
	return steps
}

// secretScanBoundary admits the GitGuardian key only in the pinned ggshield
// step of the reviewed scan job, which runs no repository code.
func secretScanBoundary(name, jobName string, job *mapping) bool {
	if name != ggshieldWorkflow || jobName != "ggshield" {
		return false
	}
	steps := jobSteps(job)
	holders := []*mapping{}
	for _, step := range steps {
		if len(secretExpressions(step)) > 0 {
			holders = append(holders, step)
		}
		if step.has("run") {
			return false
		}
	}
	return publicationEqual(job.get("permissions"), mappingOf("contents", "read")) && onlySecrets(job, ggshieldCredential) &&
		len(holders) == 1 && strings.HasPrefix(pythonStr(lookup(holders[0], "uses", "")), ggshieldImage) &&
		onlySecrets(holders[0].get("env"), ggshieldCredential)
}

// releaseDownloadBoundary admits the Ground Control read token only in the
// merged finalizer's release download, which precedes every checkout.
func releaseDownloadBoundary(name, jobName string, job *mapping, triggers any) bool {
	if name != phaseEWorkflow || jobName != "finalize" || !mergedIssueBoundary(triggers, job) {
		return false
	}
	steps := jobSteps(job)
	index, single := singleSecretHolder(steps)
	if !single {
		return false
	}
	holder := steps[index]
	if !onlySecrets(holder.get("env"), phaseECredential) || !textKeysWithin(holder, "name", "env", "run") || !holder.has("run") {
		return false
	}
	others := newMapping()
	for _, key := range job.keys {
		if key != "steps" {
			others.set(key, job.get(key))
		}
	}
	if !onlySecrets(job, phaseECredential) || len(secretExpressions(others)) > 0 {
		return false
	}
	return !checkoutThrough(steps, index)
}

// singleSecretHolder returns the index of the one step that names a secret.
func singleSecretHolder(steps []*mapping) (int, bool) {
	holders := []int{}
	for i, step := range steps {
		if len(secretExpressions(step)) > 0 {
			holders = append(holders, i)
		}
	}
	if len(holders) != 1 {
		return 0, false
	}
	return holders[0], true
}

// checkoutThrough reports whether a checkout step runs at or before index.
func checkoutThrough(steps []*mapping, index int) bool {
	for i, step := range steps {
		if strings.HasPrefix(pythonStr(lookup(step, "uses", "")), checkoutAction+"@") && i <= index {
			return true
		}
	}
	return false
}

// mergedIssueBoundary allows issue finalization after merge or an explicit dispatch.
func mergedIssueBoundary(triggers any, job *mapping) bool {
	events := object(triggers)
	if events == nil || !events.has("pull_request") || !textKeysWithin(events, "pull_request", "workflow_dispatch") {
		return false
	}
	return publicationEqual(object(events.get("pull_request")).get("types"), []any{pullRequestClosed}) &&
		actionCondition(job.get("if")) == "github.event_name == 'workflow_dispatch' || github.event.pull_request.merged == true"
}

// queueLabelBoundary admits the pull-request write token only in the reviewed
// merge-queue label job, which runs shell steps only and receives no secret (#2052).
func queueLabelBoundary(name, jobName string, job *mapping, triggers any) bool {
	if name != queueLabelWorkflow || jobName != "label" {
		return false
	}
	events := object(triggers)
	if events == nil || events.size() != 1 || !events.has("pull_request") {
		return false
	}
	pullRequest := object(events.get("pull_request"))
	types, ok := pullRequest.get("types").([]any)
	if !ok || !textKeysWithin(pullRequest, "types", "branches") {
		return false
	}
	for _, value := range types {
		if text, isText := value.(string); !isText || !slices.Contains([]string{"enqueued", "dequeued", pullRequestClosed}, text) {
			return false
		}
	}
	steps := toolingList(job.get("steps"))
	if !publicationEqual(job.get("permissions"), mappingOf("pull-requests", "write")) ||
		!textKeysWithin(job, "name", keyRunsOn, "timeout-minutes", "permissions", "steps") ||
		job.get(keyRunsOn) != "ubuntu-latest" || len(steps) == 0 || len(secretExpressions(job)) > 0 {
		return false
	}
	for _, step := range steps {
		if !textKeysWithin(orEmpty(object(step)), "name", "env", "run") {
			return false
		}
	}
	return true
}

func orEmpty(m *mapping) *mapping {
	if m == nil {
		return newMapping()
	}
	return m
}

func codeQLBoundary(name, jobName string, job *mapping, events []string) bool {
	if name != ".github/workflows/codeql.yml" || jobName != "analyze" {
		return false
	}
	for _, event := range events {
		if !slices.Contains([]string{"push", "pull_request", "merge_group", "schedule", "workflow_dispatch"}, event) {
			return false
		}
	}
	steps := toolingList(job.get("steps"))
	if job.get(keyRunsOn) != "ubuntu-24.04" || !publicationEqual(job.get("permissions"), mappingOf("contents", "read", "security-events", "write")) ||
		!textKeysWithin(job, "name", keyRunsOn, "if", "permissions", "strategy", "steps", "timeout-minutes") || len(steps) != len(codeQLSteps) {
		return false
	}
	for i, value := range steps {
		step := orEmpty(object(value))
		uses, ok := step.get("uses").(string)
		expected := newMapping()
		for _, key := range slices.Sorted(mapKeys(codeQLSteps[i].with)) {
			expected.set(key, codeQLSteps[i].with[key])
		}
		if !ok || !actionPinPattern.MatchString(uses) || strings.SplitN(uses, "@", 2)[0] != codeQLSteps[i].action ||
			!publicationEqual(step.get("with"), expected) || !textKeysWithin(step, "name", "id", "uses", "with") {
			return false
		}
	}
	return true
}

func mapKeys(m map[string]any) func(func(string) bool) {
	return func(yield func(string) bool) {
		for key := range m {
			if !yield(key) {
				return
			}
		}
	}
}

func permissionFindings(name string, permissions any, untrusted, mergedIssue, queueLabel, codeQL bool) []Finding {
	allowed := []string{}
	if mergedIssue {
		allowed = append(allowed, "issues")
	}
	if queueLabel {
		allowed = append(allowed, "pull-requests")
	}
	if codeQL {
		allowed = append(allowed, "security-events")
	}
	scopes := object(permissions)
	if scopes == nil {
		return []Finding{finding(ruleActionPerms, "job permissions must be explicit and scoped", name)}
	}
	for _, key := range scopes.keys {
		level := scopes.get(key)
		if level != "read" && level != "write" && level != "none" {
			return []Finding{finding(ruleActionPerms, "job permissions must be explicit and scoped", name)}
		}
	}
	if !untrusted {
		return nil
	}
	for _, key := range scopes.keys {
		scope, isText := key.(string)
		if scopes.get(key) == "write" && (!isText || !slices.Contains(allowed, scope)) {
			return []Finding{finding(ruleActionPerms, "PR jobs cannot hold publishing permissions", name)}
		}
	}
	return nil
}

func credentialFindings(name, jobName string, job, workflow *mapping, workflows map[string]*mapping, untrusted bool) []Finding {
	findings := []Finding{}
	exposed := len(secretExpressions(workflow.get("env"))) > 0 || len(secretExpressions(job)) > 0 &&
		!sonarBoundary(name, jobName, job, workflows) && !secretScanBoundary(name, jobName, job) &&
		!releaseDownloadBoundary(name, jobName, job, triggerValue(workflow, newMapping()))
	if untrusted && exposed {
		findings = append(findings, finding(ruleActionCreds, "PR job exposes a credential outside its reviewed boundary", name))
	}
	if job.get("secrets") == "inherit" {
		findings = append(findings, finding(ruleActionCreds, "reusable workflows must name supplied secrets", name))
	}
	return findings
}

func pinFindings(name string, step *mapping, workflows map[string]*mapping) []Finding {
	if !step.has("uses") || step.get("uses") == nil {
		return nil
	}
	uses, isText := step.get("uses").(string)
	valid := false
	switch {
	case !isText:
	case strings.HasPrefix(uses, "./"):
		_, valid = workflows[strings.TrimPrefix(uses, "./")]
	case strings.HasPrefix(uses, "docker://"):
		valid = imagePinPattern.MatchString(strings.TrimPrefix(uses, "docker://"))
	default:
		valid = actionPinPattern.MatchString(uses)
	}
	findings := []Finding{}
	if !valid {
		findings = append(findings, finding(ruleActionPin, "action must use an immutable source pin", name))
	}
	if isText && strings.HasPrefix(uses, checkoutAction+"@") && object(step.get("with")).get("persist-credentials") != false {
		findings = append(findings, finding(ruleActionCreds, "checkout must not persist credentials", name))
	}
	return findings
}

// reusableContractInvalid compares a reusable call with its native
// workflow_call declaration.
func reusableContractInvalid(target, job *mapping) bool {
	triggers := object(triggerValue(target, nil))
	if triggers == nil || !triggers.has("workflow_call") {
		return true
	}
	call := object(triggers.get("workflow_call"))
	for _, pair := range [][2]string{{"with", "inputs"}, {"secrets", "secrets"}} {
		supplied := object(lookup(job, pair[0], newMapping()))
		if supplied == nil || suppliedContractInvalid(supplied, orEmpty(object(call.get(pair[1])))) {
			return true
		}
	}
	return false
}

// suppliedContractInvalid reports whether a call supplies an undeclared name
// or omits a required one.
func suppliedContractInvalid(supplied, declared *mapping) bool {
	for _, key := range supplied.keys {
		if !declared.has(key) {
			return true
		}
	}
	for _, key := range declared.keys {
		if object(declared.get(key)).get("required") == true && !supplied.has(key) {
			return true
		}
	}
	return false
}

func jobInputFindings(name string, job *mapping, workflows map[string]*mapping) []Finding {
	findings := pinFindings(name, job, workflows)
	if uses, ok := job.get("uses").(string); ok && strings.HasPrefix(uses, "./") {
		if reusableContractInvalid(orEmpty(workflows[uses[2:]]), job) {
			findings = append(findings, finding("tooling-reusable-workflow", "reusable call differs from its declared contract", name))
		}
	}
	for _, step := range jobSteps(job) {
		findings = append(findings, pinFindings(name, step, workflows)...)
		findings = append(findings, goAcquisitionFindings(name, step)...)
	}
	containers := []any{job.get("container")}
	if services := object(job.get("services")); services != nil {
		for _, key := range services.keys {
			containers = append(containers, services.get(key))
		}
	}
	for _, container := range containers {
		findings = append(findings, containerPinFindings(name, container)...)
	}
	return findings
}

func containerPinFindings(name string, container any) []Finding {
	if container == nil {
		return nil
	}
	image := container
	if _, isText := container.(string); !isText {
		image = lookup(orEmpty(object(container)), "image", "")
	}
	if text, ok := image.(string); !ok || !imagePinPattern.MatchString(text) {
		return []Finding{finding(ruleActionPin, "container image must use a digest", name)}
	}
	return nil
}

// goAcquisitionFindings keeps the Go toolchain and tools on their admitted routes.
func goAcquisitionFindings(name string, step *mapping) []Finding {
	findings := []Finding{}
	if uses, ok := step.get("uses").(string); ok && strings.HasPrefix(uses, "actions/setup-go@") {
		findings = append(findings, finding("tooling-go-acquisition", "the Go toolchain must come from the artifact lock", name))
	}
	if run, ok := step.get("run").(string); ok && searchWithBoundary(goVersionedRun, run, false) {
		findings = append(findings, finding("tooling-go-acquisition", "Go tools must come from the locked Go tool module", name))
	}
	return findings
}
