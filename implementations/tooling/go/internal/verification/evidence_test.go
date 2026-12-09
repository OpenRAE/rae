package verification

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestParseChanges(t *testing.T) {
	parsed, err := parseChanges(strings.NewReader("R100\x00before name\x00after\nname\x00C80\x00old\x00new\x00D\x00gone\x00"))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = appendUntracked(parsed, strings.NewReader("new\x00more\tname\x00"))
	if err != nil {
		t.Fatal(err)
	}
	want := []change{
		{Kind: "R", OldPath: "before name", Path: "after\nname"},
		{Kind: "C", OldPath: "old", Path: "new"},
		{Kind: "D", Path: "gone"},
		{Kind: "A", Path: "more\tname", Untracked: true},
	}
	if !slices.Equal(parsed, want) {
		t.Fatalf("changes = %+v, want %+v", parsed, want)
	}
	for _, data := range []string{"M\x00incomplete", "R100\x00only-one\x00", "A\x00../escape\x00", "U\x00conflict\x00", "C999\x00before\x00after\x00"} {
		if _, err := parseChanges(strings.NewReader(data)); err == nil {
			t.Errorf("accepted malformed changes %q", data)
		}
	}
}

func TestChangeSelectionRejectsPartialStream(t *testing.T) {
	root := fixture(t)
	write(t, root, "info.txt", "trailing \n")
	commit(t, root, "tracked whitespace defect")
	write(t, root, "sample/selected_test.go", sampleTest)
	bin := t.TempDir()
	write(t, bin, "git", "#!/bin/sh\ncase \"$1\" in\n  rev-parse) printf '%040d\\n' 0 ;;\n  diff) printf 'A\\000sample/selected_test.go\\000'; head -c 16777216 /dev/zero ;;\n  *) exit 99 ;;\nesac\n")
	if err := os.Chmod(filepath.Join(bin, "git"), 0700); err != nil { // #nosec G302 -- This private test helper must be owner-executable.
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	got := invoke(t, root)
	expectStage(t, got, "change-selection", "error")
	if got.ExitCode != 1 {
		t.Fatalf("invalid stream returned aggregate exit %d", got.ExitCode)
	}
	if selected := expectStage(t, got, "selected-tests", "skipped"); len(selected.Tests) != 0 {
		t.Fatalf("invalid stream exposed a partial result: %+v", selected)
	}
	if _, err := os.Stat(filepath.Join(root, "sample", "selected-ran")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("test ran from a truncated diff")
	}
}

func TestChangedTestSelection(t *testing.T) {
	root := fixture(t)
	write(t, root, "sample/only.go", "package sample\n")
	expectStage(t, invoke(t, root), "selected-tests", "skipped")
	if packagePath("sample/sub...dir") {
		t.Fatal("recursive Go pattern accepted")
	}
	if _, _, err := observedTests([]byte("{\"Action\":\"pass\",\"Package\":\"example.com/sample\"}\n"), []string{"TestSelected"}); err == nil {
		t.Fatal("no-match result accepted")
	}
	write(t, root, "huge_test.go", strings.Repeat("x", sourceLimit+1))
	handle, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = handle.Close() }()
	checkout := runner{root: handle}
	if _, err := checkout.testsIn("huge_test.go"); err == nil {
		t.Fatal("oversized Go test source accepted")
	}
	link := filepath.Join(root, "linked_test.go")
	if err := os.Symlink("sample/other_test.go", link); err != nil {
		t.Fatal(err)
	}
	if _, err := checkout.testsIn("linked_test.go"); err == nil {
		t.Fatal("symbolic link accepted as Go test source")
	}
}

func TestCoverageFloor(t *testing.T) {
	for _, tc := range []struct{ input, status string }{
		{"total:\t(statements)\t90.0%\n", statusPassed},
		{"total:\t(statements)\t89.9%\n", statusFailed},
		{"total:\t(statements)\tNaN%\n", statusError},
		{"total:\t(statements)\t99.1\n", statusError},
		{"total:\t(statements)\t101.0%\n", statusError},
		{"", statusError},
	} {
		if got := coverageFloor([]byte(tc.input)); got.Status != tc.status {
			t.Errorf("profile %q returned %q, want %q", tc.input, got.Status, tc.status)
		}
	}
}

func TestLatencyReferenceCohort(t *testing.T) {
	entry := "{\"run\":{\"created_at\":\"2026-01-01T10:00:00Z\",\"run_started_at\":\"2026-01-01T10:00:02Z\"},\"jobs\":[{\"name\":\"verify\",\"conclusion\":\"failure\",\"completed_at\":\"2026-01-01T10:00:05Z\"},{\"name\":\"fast-feedback\",\"conclusion\":\"failure\",\"completed_at\":\"2026-01-01T10:00:03Z\"},{\"name\":\"other\",\"conclusion\":\"success\",\"completed_at\":\"2026-01-01T10:00:06Z\"}]}"
	rerun := strings.Replace(entry, "\"created_at\":", "\"run_attempt\":2,\"created_at\":", 1)
	data := "[" + entry + "," + rerun + ",{\"run\":{\"run_attempt\":true},\"jobs\":null}]"
	samples, err := readCohort(strings.NewReader(data), []string{"verify"})
	if err != nil {
		t.Fatal(err)
	}
	summary := samples.summary()
	if summary.Runs != 3 || summary.RerunAttempts != 1 {
		t.Fatalf("run counts: %+v", summary)
	}
	checkMetric(t, summary.Queue, 1, 2)
	checkMetric(t, summary.Execution, 2, 4)
	checkMetric(t, summary.FirstFailure, 2, 1)
	checkMetric(t, summary.FinalRequired, 2, 3)
	checkMetric(t, statistics([]float64{5, 1}), 2, 3)
	if got := statistics([]float64{5, 1}); got.P95 == nil || *got.P95 != 4.8 {
		t.Fatalf("wrong p95: %+v", got)
	}
	large := "[{\"run\":{\"metadata\":\"" + strings.Repeat("a", outputLimit+1) + "\"}}]"
	if samples, err := readCohort(strings.NewReader(large), nil); err != nil || samples.runs != 1 {
		t.Fatalf("large valid cohort: samples=%+v err=%v", samples, err)
	}
	if samples, err := readCohort(strings.NewReader("[]"), nil); err != nil || samples.summary().Queue.Median != nil {
		t.Fatalf("empty cohorts must retain null metrics, error=%v", err)
	}
}

func checkMetric(t *testing.T, metric timingStatistics, count int, median float64) {
	t.Helper()
	if metric.Count != count || metric.Median == nil || *metric.Median != median {
		t.Errorf("metric = %+v, want count %d and median %g", metric, count, median)
	}
}

func TestLatencyAcceptsISOForms(t *testing.T) {
	for _, tc := range []struct {
		name, created, started, completed string
		queue, execution                  float64
	}{
		{"compact offsets", "2026-01-01T10:00:00+0000", "2026-01-01T10:00:01+00:00", "2026-01-01T15:30:04+0530", 1, 3},
		{"basic with offsets", "20260101T100000+0000", "20260101T100001+00:00", "20260101T153004+0530", 1, 3},
		{"basic without offsets", "20260101", "20260101T000001", "20260101T000004", 1, 3},
		{"minute precision", "2026-01-01T10:00", "2026-01-01T10:01", "2026-01-01T10:02", 60, 60},
		{"week date", "2026-W01-1T10:00:00Z", "2026W011T100002Z", "2025-12-29T10:00:05Z", 2, 3},
		{"lowercase separator", "2026-01-01t10:00:00Z", "20260101t100002Z", "2026-01-01t10:00:05Z", 2, 3},
		{"single Unicode separator", "2026-W01-1t10:00:00Z", "2025-12-29W10:00:02Z", "2025-12-29\u00b710:00:05Z", 2, 3},
		{"fractional offsets", "2026-01-01T10:00:00+05:30:45.125", "2026-01-01T04:29:16.875Z", "2026-01-01T10:00:05+053045,125", 2, 3},
		{"negative fractional offset", "2026-01-01T10:00:00-000000.1", "2026-01-01T10:00:02.1Z", "2026-01-01T10:00:05.1Z", 2, 3},
		{"normalized offset fields", "2026-01-01T10:00:00+00:60:99", "2026-01-01T08:58:23Z", "2026-01-01T08:58:26Z", 2, 3},
		{"fraction crosses a second", "2026-01-01T10:00:00.999999Z", "2026-01-01T10:00:01Z", "2026-01-01T10:00:04Z", 0.000001, 3},
		{"date with bare Z", "2026-01-01Z", "2026-01-01T00:00:02", "2026-01-01T00:00:05", 2, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const template = `[{"run":{"created_at":%q,"run_started_at":%q},"jobs":[{"name":"verify","conclusion":"failure","completed_at":%q}]}]`
			cohort := fmt.Sprintf(template, tc.created, tc.started, tc.completed)
			samples, err := readCohort(strings.NewReader(cohort), []string{"verify"})
			if err != nil {
				t.Fatal(err)
			}
			summary := samples.summary()
			checkMetric(t, summary.Queue, 1, tc.queue)
			checkMetric(t, summary.Execution, 1, tc.execution)
			checkMetric(t, summary.FirstFailure, 1, tc.execution)
			checkMetric(t, summary.FinalRequired, 1, tc.execution)
		})
	}
}

func TestLatencyIgnoresInvalidTimestamps(t *testing.T) {
	for _, invalid := range []string{
		"0000-01-02T00:00:00Z",
		"2026-01-02T2:05:07Z",
		"2026-01-02T12:05:07+24:00",
		"2026-01-02T12:05:07+23:59:60",
		"2026-01-02Z12:05:07",
	} {
		if got := parseTimestamp(json.RawMessage(strconv.Quote(invalid))); got != nil {
			t.Errorf("parseTimestamp(%q) = %+v, want nil", invalid, got)
		}
	}
}

func TestLatencyAttemptEvidence(t *testing.T) {
	const entry = `[{"run":%s,"jobs":[
		{"name":"verify","conclusion":"success","completed_at":"2026-01-01T10:00:05Z"},
		{"name":"sonar","conclusion":"success","completed_at":"2026-01-01T10:00:06Z"},
		{"name":"fast-feedback","conclusion":"failure","completed_at":"2026-01-01T09:00:00Z"},
		{"name":"untracked","conclusion":"failure","completed_at":"2026-01-01T10:00:03Z"}]}]`
	for _, tt := range []struct {
		name, run       string
		queue, required int
		reruns          int
	}{
		{"missing attempt", `{"created_at":"2026-01-01T10:00:00Z","run_started_at":"2026-01-01T10:00:02Z"}`, 2, 4, 0},
		{"explicit first attempt", `{"run_attempt":1,"created_at":"2026-01-01T10:00:00Z","run_started_at":"2026-01-01T10:00:02Z"}`, 2, 4, 0},
		{"first attempt with no start", `{"created_at":"2026-01-01T10:00:02Z"}`, 0, 4, 0},
		{"rerun uses own start", `{"run_attempt":3,"created_at":"2026-01-01T09:00:00Z","run_started_at":"2026-01-01T10:00:02Z"}`, -1, 4, 1},
		{"rerun with no start", `{"run_attempt":3,"created_at":"2026-01-01T09:00:00Z"}`, -1, -1, 1},
		{"negative elapsed", `{"created_at":"2026-01-01T11:01:00Z","run_started_at":"2026-01-01T11:00:00Z"}`, -1, -1, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := readLatencyReport(t, fmt.Sprintf(entry, tt.run))
			checkAttemptReport(t, got, tt.queue, tt.required, tt.reruns)
		})
	}
	for _, invalid := range []string{"0", "-1", `"3"`, "true", "3.0"} {
		run := fmt.Sprintf(`{"run_attempt":%s,"created_at":"2026-01-01T09:00:00Z","run_started_at":"2026-01-01T10:00:02Z"}`, invalid)
		checkAttemptReport(t, readLatencyReport(t, fmt.Sprintf(entry, run)), -1, 4, 0)
	}
}

func readLatencyReport(t *testing.T, data string) latencySummary {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := Run(t.Context(), []string{"latency"}, strings.NewReader(data), &stdout, &stderr); code != 0 {
		t.Fatalf("latency exited %d: %s", code, &stderr)
	}
	var report latencySummary
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func checkAttemptReport(t *testing.T, got latencySummary, queue, required, reruns int) {
	t.Helper()
	if got.Runs != 1 || got.RerunAttempts != reruns || got.FirstFailure.Count != 0 {
		t.Errorf("unexpected attempt summary: %+v", got)
	}
	for _, metric := range []struct {
		got  timingStatistics
		want int
	}{{got.Queue, queue}, {got.FinalRequired, required}, {got.Execution, required}} {
		if metric.want >= 0 {
			checkMetric(t, metric.got, 1, float64(metric.want))
		} else if metric.got.Count != 0 || metric.got.Median != nil || metric.got.P95 != nil {
			t.Errorf("metric with no samples is %+v", metric.got)
		}
	}
}

func TestLatencyRefusesInvalidInput(t *testing.T) {
	mixed := "[{\"run\":{\"created_at\":\"2026-01-01T10:00:00Z\",\"run_started_at\":\"2026-01-01T10:00:02\"}}]"
	for _, raw := range []string{
		"{}", "[", "[] {}", "[1]", "[{\"run\":{ },\"jobs\":[1]}]", "[{\"run\":{},\"jobs\":{}}]",
		"[{\"run\":{\"bad\":\"" + string([]byte{0xff}) + "\"}}]",
		"[" + strings.Repeat("[", 1001) + "0" + strings.Repeat("]", 1001) + "]",
		"[{\"run\":{\"id\":" + strings.Repeat("1", 4301) + "}}]", mixed,
	} {
		var output, stderr bytes.Buffer
		if code := Run(t.Context(), []string{"latency"}, strings.NewReader(raw), &output, &stderr); code != 1 || output.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("invalid cohort with %d bytes: exit=%d, stdout=%q", len(raw), code, &output)
		}
	}
}

func TestLatencyAllowsDifferentOffsetModesAcrossRuns(t *testing.T) {
	const entry = `{"run":{"created_at":"2026-01-01T10:00:00%[1]s","run_started_at":"2026-01-01T10:01:00%[1]s"}}`
	got := readLatencyReport(t, "["+fmt.Sprintf(entry, "Z")+","+fmt.Sprintf(entry, "")+"]")
	checkMetric(t, got.Queue, 2, 60)
}

func TestShardManifestParity(t *testing.T) {
	scope := shardFixture()
	want := [][]string{scope.NodeIDs[1:], {}, scope.NodeIDs[:1]}
	for index := range scope.Count {
		data, err := json.Marshal(manifest{shardScope: scope, Index: &index})
		if err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		if code := Run(t.Context(), []string{"shard-plan"}, bytes.NewReader(data), &stdout, &stderr); code != 0 {
			t.Fatalf("shard plan exit %d: %s", code, &stderr)
		}
		var result manifest
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || result.Algorithm != shardAlgorithm || !slices.Equal(result.NodeIDs, want[index]) {
			t.Fatalf("shard %d result: %s", index, &stdout)
		}
	}
	evidence := shardEvidenceForTest()
	raw, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if code := Run(t.Context(), []string{"verify-shards"}, bytes.NewReader(raw), io.Discard, io.Discard); code != 0 {
		t.Errorf("valid pytest partition exited %d", code)
	}
}

func TestShardManifestRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*shardEvidence)
	}{
		{"count zero", func(e *shardEvidence) { e.Count = 0 }},
		{"count too large", func(e *shardEvidence) { e.Count = 65 }},
		{"missing index", func(e *shardEvidence) { e.Manifests[0].Index = nil }},
		{"negative index", func(e *shardEvidence) { e.Manifests[0].Index = new(-1) }},
		{"repeated index", func(e *shardEvidence) { e.Manifests[0].Index = e.Manifests[1].Index }},
		{"missing field", func(e *shardEvidence) { e.Manifests[0].NodeIDs = nil }},
		{"empty canonical", func(e *shardEvidence) { e.NodeIDs = []string{} }},
		{"duplicate canonical", func(e *shardEvidence) { e.NodeIDs = []string{"same", "same"} }},
		{"empty identity", func(e *shardEvidence) { e.NodeIDs[0] = "" }},
		{"drifted count", func(e *shardEvidence) { e.Manifests[0].Count-- }},
		{"drifted source", func(e *shardEvidence) { e.Manifests[0].SourceSHA = new("other") }},
		{"missing suite", func(e *shardEvidence) { e.Manifests[0].SuiteExpression = nil }},
		{"unsupported version", func(e *shardEvidence) { e.Manifests[0].Algorithm = "v2" }},
		{"missing manifest", func(e *shardEvidence) { e.Manifests = e.Manifests[:2] }},
		{"missing node", func(e *shardEvidence) { e.Manifests[0].NodeIDs = e.Manifests[0].NodeIDs[1:] }},
		{"overlap", func(e *shardEvidence) { e.Manifests[1].NodeIDs = e.Manifests[0].NodeIDs }},
		{"wrong owner", func(e *shardEvidence) { e.Manifests[0].NodeIDs = e.Manifests[2].NodeIDs }},
		{"unknown node", func(e *shardEvidence) { e.Manifests[1].NodeIDs = []string{"new"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence := shardEvidenceForTest()
			tc.edit(&evidence)
			raw, err := json.Marshal(evidence)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkPartition(raw); err == nil {
				t.Fatal("invalid partition accepted")
			}
		})
	}
	for _, raw := range []string{"{", "{\"source_sha\":\"" + string([]byte{0xff}) + "\"}", "{\"shard_count\":" + strings.Repeat("1", 4301) + "}", strings.Repeat("[", 1001) + strings.Repeat("]", 1001)} {
		if code := Run(t.Context(), []string{"verify-shards"}, strings.NewReader(raw), io.Discard, io.Discard); code != 1 {
			t.Errorf("malformed evidence exited %d", code)
		}
	}
}

func TestShardPartitionMatchesReferenceWithDifferentSuiteAnnotation(t *testing.T) {
	evidence := shardEvidenceForTest()
	evidence.Manifests[0].SuiteExpression = new("different display annotation")
	raw, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run(t.Context(), []string{laneVerifyShards}, bytes.NewReader(raw), &stdout, &stderr); code != 0 {
		t.Fatalf("complete partition returned %d: %s", code, &stderr)
	}
	if strings.TrimSpace(stdout.String()) != `{"status":"passed"}` {
		t.Errorf("partition verdict = %q, want the passing report", stdout.String())
	}
}

func TestShardAssignmentMatchesReferenceAcrossCounts(t *testing.T) {
	fixture := shardFixture()
	for _, tt := range []struct {
		count  int
		owners []int
	}{{1, []int{0, 0, 0}}, {4, []int{3, 3, 3}}, {6, []int{5, 3, 3}}, {64, []int{47, 7, 11}}} {
		fixture.Count = tt.count
		if !validScope(fixture) {
			t.Fatalf("valid count %d rejected", tt.count)
		}
		for index, node := range fixture.NodeIDs {
			if owner := shardOwner(node, tt.count); owner != tt.owners[index] {
				t.Errorf("count %d assigns %q to %d, want %d", tt.count, node, owner, tt.owners[index])
			}
		}
	}
}

func TestShardPlanWritesOnlyCompleteEvidence(t *testing.T) {
	fixture := shardFixture()
	fixture.NodeIDs = append(fixture.NodeIDs, "")
	raw, err := json.Marshal(manifest{shardScope: fixture, Index: new(0)})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run(t.Context(), []string{laneShardPlan}, bytes.NewReader(raw), &stdout, &stderr); code != 1 {
		t.Errorf("invalid evidence returned exit %d, want 1", code)
	}
	if stdout.Len() != 0 || stderr.Len() == 0 {
		t.Errorf("invalid evidence produced stdout %q and stderr %q", &stdout, &stderr)
	}
}

func TestShardPlanPreservesEachRunScope(t *testing.T) {
	for _, source := range []string{"first source", "second source"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			fixture := shardFixture()
			fixture.SourceSHA = &source
			raw, err := json.Marshal(manifest{shardScope: fixture, Index: new(0)})
			if err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			if code := Run(t.Context(), []string{laneShardPlan}, bytes.NewReader(raw), &stdout, &stderr); code != 0 {
				t.Fatalf("shard plan returned %d: %s", code, &stderr)
			}
			var got manifest
			if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.SourceSHA == nil || *got.SourceSHA != source || !slices.Equal(got.NodeIDs, fixture.NodeIDs[1:]) {
				t.Errorf("manifest %s, want source %q and nodes %v", &stdout, source, fixture.NodeIDs[1:])
			}
		})
	}
}

func shardFixture() shardScope {
	return shardScope{
		SourceSHA: new("abcd"), SuiteExpression: new("not fuzz and not integration"), Count: 3,
		NodeIDs: []string{"tests/test_sample.py::test_one", "tests/test_sample.py::test_two[one]", "tests/test_sample.py::test_three"},
	}
}

func shardEvidenceForTest() shardEvidence {
	scope := shardFixture()
	evidence := shardEvidence{shardScope: scope}
	for index, ids := range [][]string{scope.NodeIDs[1:], {}, scope.NodeIDs[:1]} {
		owned := scope
		owned.NodeIDs = ids
		evidence.Manifests = append(evidence.Manifests, manifest{shardScope: owned, Algorithm: shardAlgorithm, Index: &index})
	}
	return evidence
}

func TestUntrackedWhitespaceDoesNotPassOnOutputLimit(t *testing.T) {
	root := fixture(t)
	write(t, root, "sample.txt", "trailing \n")
	bin := t.TempDir()
	write(t, bin, "git", "#!/bin/sh\nhead -c 16777217 /dev/zero\nexit 1\n")
	// #nosec G302 -- This private test helper must be owner-executable.
	if err := os.Chmod(filepath.Join(bin, "git"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	handle, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = handle.Close() }()
	checkout := runner{root: handle, dir: root}
	if result := checkout.untrackedWhitespace(t.Context(), "sample.txt"); result.Status != statusError || result.ExitCode == 0 {
		t.Fatalf("overflow converted to success: %+v", result)
	}
}

func TestReferenceJSONFieldMatchingIsCaseSensitive(t *testing.T) {
	for _, tc := range []struct{ lane, input string }{
		{"latency", "[{\"RUN\":{},\"jobs\":[]}]"},
		{laneShardPlan, "{\"SOURCE_SHA\":\"abcd\",\"suite_expression\":\"test\",\"shard_count\":1,\"shard_index\":0,\"node_ids\":[]}"},
		{laneVerifyShards, "{\"source_sha\":\"abcd\",\"suite_expression\":\"test\",\"shard_count\":1,\"node_ids\":[\"one\"],\"manifests\":[{\"source_sha\":\"abcd\",\"suite_expression\":\"test\",\"shard_count\":1,\"shard_index\":0,\"node_ids\":[\"one\"],\"ALGORITHM_VERSION\":\"sha256-nodeid-v1\"}]}"},
	} {
		var output bytes.Buffer
		if code := Run(t.Context(), []string{tc.lane}, strings.NewReader(tc.input), &output, io.Discard); code != 1 || output.Len() != 0 {
			t.Errorf("%s accepted a case-variant field: exit %d, output %q", tc.lane, code, &output)
		}
	}
}
