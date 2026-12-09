package governance

import (
	"slices"
	"strings"
	"testing"
)

func oracleKnown(path []string, value any) oracleFact {
	return oracleFact{path: path, state: "known", value: value, hasValue: true}
}

func expectOracleCapture(t *testing.T, got, want oracleCaptureResult, err error) {
	t.Helper()
	expectOracle(t, got.operationalCount, want.operationalCount, err)
	for _, items := range []struct {
		got  []oracleCaptureItem
		want []oracleCaptureItem
	}{
		{got.collected, want.collected}, {got.retained, want.retained}, {got.exported, want.exported},
	} {
		expectOracle(t, len(items.got), len(items.want), nil)
		for index, item := range items.got {
			expectOracle(t, item, items.want[index], nil)
		}
	}
}

// Regression cases in implementations/python/tests/test_issue_1201_description_lifecycle.py.
func TestDescriptionLifecycleReferenceVersion(t *testing.T) {
	// test_version_relations_are_named_and_do_not_use_lexicographic_order
	versions := []string{"7.9.0", "7.10.0", "7.11.0"}
	relation := "numeric-triplet/v1"
	for _, tc := range []struct {
		name   string
		bounds oracleVersionBounds
		want   oracleAtom
	}{
		{"open-lower", oracleVersionBounds{relation: relation, lower: &versions[0]}, oracleAtom{"7.10.0", "7.11.0"}},
		{"open-upper", oracleVersionBounds{relation: relation, upper: &versions[1]}, oracleAtom{"7.9.0"}},
		{"closed-point", oracleVersionBounds{relation: relation, lower: &versions[1], upper: &versions[1], lowerClosed: true, upperClosed: true}, oracleAtom{"7.10.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := oracleVersionDomain(versions, tc.bounds)
			expectOracle(t, got, tc.want, err)
		})
	}

	t.Run("bad-version-input", func(t *testing.T) {
		for _, invalid := range []string{"7.10.0-apt1", "7.10", "7..0", "７.10.0", "7.+10.0"} {
			_, err := oracleVersionDomain([]string{invalid}, oracleVersionBounds{relation: relation, lower: &versions[0]})
			expectOracleError(t, err, "incomparable-version")
		}
		empty := ""
		_, err := oracleVersionDomain(nil, oracleVersionBounds{relation: relation, lower: &empty})
		expectOracleError(t, err, "incomparable-version")
		_, err = oracleVersionDomain(versions, oracleVersionBounds{relation: "universal-semver"})
		expectOracleError(t, err, "unsupported-version-relation")
	})

	t.Run("bounded-domain", func(t *testing.T) {
		largest := strings.Repeat("9", 60) + ".0.0"
		bounds := oracleVersionBounds{relation: relation, lower: &versions[0]}
		got, err := oracleVersionDomain([]string{largest}, bounds)
		expectOracle(t, got, oracleAtom{largest}, err)
		_, err = oracleVersionDomain([]string{"9" + largest}, bounds)
		expectOracleError(t, err, "incomparable-version")

		full := make([]string, 257)
		for i := range full {
			full[i] = versions[1]
		}
		got, err = oracleVersionDomain(full[:256], bounds)
		expectOracle(t, len(got), 256, err)
		_, err = oracleVersionDomain(full, bounds)
		expectOracleError(t, err, "limit-exceeded")
		_, err = oracleVersionDomain(full, oracleVersionBounds{relation: "universal-semver"})
		expectOracleError(t, err, "unsupported-version-relation")
	})

	t.Run("retains-offer-order", func(t *testing.T) {
		got, err := oracleVersionDomain([]string{"7.11.0", "07.10.0", "7.9.0", "7.10.0"}, oracleVersionBounds{
			relation: relation, lower: &versions[1], lowerClosed: true,
		})
		expectOracle(t, got, oracleAtom{"7.11.0", "07.10.0", "7.10.0"}, err)
	})
}

func TestDescriptionLifecycleReferenceKnowledge(t *testing.T) {
	// test_partial_capture_keeps_unknown_redacted_absence_and_contradiction_separate
	osPath, versionPath := []string{"os"}, []string{"version"}
	rules := []any{oracleRecordOf(oracleRequired("os", oracleAtom{"Kali"}), oracleRequired("version", oracleAtom{"1"}))}
	universe := []any{
		oracleObject{{"os", "Kali"}, {"version", "1"}},
		oracleObject{{"os", "Kali"}, {"version", "2"}},
		oracleObject{{"os", "Debian"}},
	}
	facts := []oracleFact{oracleKnown(osPath, "Kali"), {path: versionPath, state: "unknown"}}
	for _, tc := range []struct {
		name  string
		facts []oracleFact
		want  string
	}{
		{"unknown", facts, "unresolved"},
		{"redacted", []oracleFact{{path: versionPath, state: "redacted"}}, "unresolved"},
		{"not-applicable", []oracleFact{{path: versionPath, state: "not-applicable"}}, "unresolved"},
		{"absent", []oracleFact{{path: versionPath, state: "absent"}}, "violated"},
		{"known", []oracleFact{oracleKnown(versionPath, "1")}, "satisfied-in-finite-universe"},
		{"contradictory", []oracleFact{oracleKnown(osPath, "Kali"), oracleKnown(osPath, "Debian")}, "contradictory-or-unrepresented"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := oracleAssess(rules, tc.facts, universe)
			expectOracle(t, got, tc.want, err)
		})
	}

	t.Run("invalid-facts", func(t *testing.T) {
		for _, tc := range []struct {
			fact oracleFact
			code string
		}{
			{oracleFact{path: versionPath, state: "redacted", value: "hidden", hasValue: true}, "knowledge-value-forbidden"},
			{oracleFact{path: versionPath, state: "redacted", hasValue: true}, "knowledge-value-forbidden"},
			{oracleFact{path: versionPath, state: "unmeasured"}, "invalid-knowledge-state"},
			{oracleFact{path: versionPath, state: "known"}, "invalid-value"},
			// test_source_and_model_budgets_include_direct_input_shapes
			{oracleKnown(nil, oracleObject{{"x", true}}), "fact-needs-leaf"},
			{oracleKnown(make([]string, 33), 1), "limit-exceeded"},
		} {
			_, err := oracleAssess(rules, []oracleFact{tc.fact}, universe)
			expectOracleError(t, err, tc.code)
		}
	})

	t.Run("null-is-observed", func(t *testing.T) {
		rule := oracleRecordOf(oracleRequired("version", oracleAtom{nil}))
		worlds := []any{oracleObject{}, oracleObject{{"version", nil}}}
		got, err := oracleAssess([]any{rule}, []oracleFact{oracleKnown(versionPath, nil)}, worlds)
		expectOracle(t, got, "satisfied-in-finite-universe", err)
		got, err = oracleAssess([]any{rule}, []oracleFact{{path: versionPath, state: "absent"}}, worlds)
		expectOracle(t, got, "violated", err)
	})

	t.Run("promotion", func(t *testing.T) {
		want := oracleRecordOf(oracleRequired("os", oracleAtom{"Kali"}))
		got, err := oraclePromote(facts, [][]string{osPath})
		expectOracle(t, got, want, err)
		_, err = oraclePromote(facts, [][]string{versionPath})
		expectOracleError(t, err, "promotion-needs-known-fact")
		expectOracle(t, facts, []oracleFact{
			oracleKnown([]string{"os"}, "Kali"), {path: []string{"version"}, state: "unknown"},
		}, nil)

		nestedPath := []string{"os", "family"}
		nested := []oracleFact{oracleKnown(osPath, "Kali"), oracleKnown(nestedPath, "Linux"), oracleKnown(versionPath, nil)}
		got, err = oraclePromote(nested, [][]string{versionPath, nestedPath})
		expectOracle(t, got, oracleRecordOf(
			oracleRequired("os", oracleRecordOf(oracleRequired("family", oracleAtom{"Linux"}))),
			oracleRequired("version", oracleAtom{nil}),
		), err)
		_, err = oraclePromote(nested, [][]string{osPath, nestedPath})
		expectOracleError(t, err, "promotion-path-conflict")
		_, err = oraclePromote(nested, [][]string{nestedPath, osPath})
		expectOracleError(t, err, "promotion-path-conflict")
		_, err = oraclePromote(nested, [][]string{osPath, osPath})
		expectOracleError(t, err, "promotion-path-conflict")
		_, err = oraclePromote([]oracleFact{oracleKnown(nil, "root")}, [][]string{nil})
		expectOracleError(t, err, "promotion-needs-known-fact")
	})

	// test_knowledge_never_grants_backend_discretion
	t.Run("knowledge-does-not-open-scope", func(t *testing.T) {
		request := oracleRecordOf(oracleRequired("os", oracleAtom{"Kali"}))
		candidate := oracleObject{{"extra", "unrequested"}, {"os", "Kali"}}
		accepted, err := oracleAccepts(request, candidate, oracleBudget)
		expectOracle(t, accepted, true, err)
		assessment, err := oracleAssess([]any{request}, []oracleFact{{path: []string{"extra"}, state: "unknown"}}, []any{candidate})
		expectOracle(t, assessment, "satisfied-in-finite-universe", err)
		expectOracleChoice(t, []any{request}, []any{candidate}, oracleChoiceOptions{policy: "closed"}, nil, false)
		options := oracleChoiceOptions{policy: "closed", scopes: []oracleScope{{posture: "open"}}}
		expectOracleChoice(t, []any{request}, []any{candidate}, options, candidate, true)
	})
}

func TestDescriptionLifecycleReferenceProjection(t *testing.T) {
	// test_requested_choice_report_is_not_a_measurement_or_full_inventory
	selection := oracleObject{
		{"os", "Kali"}, {"internal_route", "private-cache"}, {"software", oracleObject{{"nmap", "7.95"}}},
	}
	paths := [][]string{{"os"}, {"software", "nmap"}}
	report, err := oracleReportChoice(selection, paths)
	expectOracle(t, report, oracleChoiceReport{basis: "backend-selected", facts: []oracleFact{
		oracleKnown(paths[0], "Kali"), oracleKnown(paths[1], "7.95"),
	}}, err)
	report, err = oracleReportChoice(selection, nil)
	expectOracle(t, len(report.facts), 0, err)
	expectOracle(t, selection[1], oracleMember{"internal_route", "private-cache"}, nil)

	_, err = oracleReportChoice(selection, [][]string{{"missing"}})
	expectOracleError(t, err, "unavailable-report-depth")
	_, err = oracleReportChoice(selection, [][]string{{"software"}})
	expectOracleError(t, err, "report-needs-leaf-path")
	report, err = oracleReportChoice(oracleObject{{"null", nil}}, [][]string{{"null"}})
	expectOracle(t, report.facts, []oracleFact{oracleKnown([]string{"null"}, nil)}, err)

	full := make([][]string, 257)
	for i := range full {
		full[i] = paths[0]
	}
	report, err = oracleReportChoice(selection, full[:256])
	expectOracle(t, len(report.facts), 256, err)
	_, err = oracleReportChoice(selection, full)
	expectOracleError(t, err, "limit-exceeded")
}

func TestDescriptionLifecycleReferenceCapture(t *testing.T) {
	// test_detailed_filesystem_no_data_does_not_invoke_a_collector
	t.Run("no-data", func(t *testing.T) {
		request := oracleRecordOf(
			oracleRequired("image", oracleAtom{"sha256:fixture"}),
			oracleRequired("files", oracleRecord{
				fields: []oracleField{oracleRequired("config", oracleAtom{"exact-content"})}, closed: true, universe: "modeled-files/v1",
			}),
		)
		selected := oracleObject{{"files", oracleObject{{"config", "exact-content"}}}, {"image", "sha256:fixture"}}
		expectOracleChoice(t, []any{request}, []any{selected}, oracleChoiceOptions{policy: "closed"}, selected, true)
		key := oracleCaptureKey{[]string{"node"}, "filesystem-trace"}
		producer := oracleProducer{key, func() any {
			t.Fatal("no-data scope invoked the producer")
			return nil
		}}
		got, err := oracleCapture([]oracleDemand{{mode: "none", forbidExperimental: true}}, []oracleProducer{producer}, []oracleCaptureKey{key}, nil)
		expectOracleCapture(t, got, oracleCaptureResult{}, err)
	})

	// test_mixed_component_demands_and_explicit_retention_export
	t.Run("mixed-demands", func(t *testing.T) {
		packets := oracleCaptureKey{[]string{"links", "observed"}, "packets"}
		ops := oracleCaptureKey{[]string{"nodes", "operational"}, "health"}
		silent := oracleCaptureKey{[]string{"nodes", "silent"}, "trace"}
		var called []oracleCaptureKey
		keys := []oracleCaptureKey{packets, ops, silent}
		producers := make([]oracleProducer, 0, len(keys))
		for _, key := range keys {
			producers = append(producers, oracleProducer{key, func() any {
				called = append(called, key)
				return []any{"event"}
			}})
		}
		demands := []oracleDemand{
			{mode: "operational"},
			{scope: packets.path, mode: "selected", streams: []string{"packets"}, retain: true},
			{scope: ops.path, mode: "inherit"},
			{scope: silent.path, mode: "none", forbidExperimental: true},
		}
		want := []oracleCaptureItem{{packets, []any{"event"}}}
		got, err := oracleCapture(demands, producers, keys, []oracleCaptureKey{ops})
		expectOracleCapture(t, got, oracleCaptureResult{collected: want, retained: want, operationalCount: 1}, err)
		expectOracle(t, called, []oracleCaptureKey{packets, ops}, nil)

		called = nil
		got, err = oracleCapture(demands, producers, keys, []oracleCaptureKey{packets})
		expectOracleCapture(t, got, oracleCaptureResult{collected: want, retained: want, operationalCount: 1}, err)
		expectOracle(t, called, []oracleCaptureKey{packets}, nil)
	})
}

func TestDescriptionLifecycleReferencePreflight(t *testing.T) {
	// test_unsupported_capture_and_prohibition_conflicts_fail_before_any_collection
	stream := "packets"
	valid := oracleCaptureKey{[]string{"first"}, stream}
	target := oracleCaptureKey{[]string{"node"}, stream}
	source := func() any {
		t.Fatal("capture invoked a producer before admitting the full plan")
		return nil
	}
	producers := []oracleProducer{{valid, source}, {target, source}}
	supported := []oracleCaptureKey{valid, target}
	for _, tc := range []struct {
		name        string
		demands     []oracleDemand
		supported   []oracleCaptureKey
		operational []oracleCaptureKey
		code        string
	}{
		{"unsupported", []oracleDemand{{mode: "selected", streams: []string{stream}}}, supported[:1], nil, "unsupported-capture"},
		{"unknown-stream", []oracleDemand{{mode: "selected", streams: []string{"absent"}}}, supported, nil, "unsupported-capture"},
		{"missing-required-stream", []oracleDemand{{mode: "selected"}}, supported, nil, "capture-scope-required"},
		{"experimental-blocked", []oracleDemand{{mode: "none", forbidExperimental: true}, {scope: target.path, mode: "selected", streams: []string{stream}}}, supported, supported[:1], "policy-conflict"},
		{"operational-blocked", []oracleDemand{{mode: "none", forbidden: []string{stream}}}, supported, supported, "policy-conflict"},
		{"operational-unavailable", nil, supported, []oracleCaptureKey{{[]string{"unknown"}, stream}}, "operational-input-unavailable"},
		{"duplicate-scope", []oracleDemand{{mode: "none"}, {scope: []string{}, mode: "operational"}}, nil, nil, "duplicate-demand-scope"},
		{"invalid-mode", []oracleDemand{{mode: "unknown"}}, supported, nil, "invalid-demand"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := oracleCapture(tc.demands, producers, tc.supported, tc.operational)
			expectOracleError(t, err, tc.code)
		})
	}

	t.Run("plan-size-bound", func(t *testing.T) {
		sources := make([]oracleProducer, 254)
		for i := range sources {
			sources[i] = oracleProducer{oracleCaptureKey{[]string{string(rune('一' + i))}, stream}, source}
		}
		keys := []oracleCaptureKey{sources[0].key}
		demands := []oracleDemand{{mode: "none"}}
		got, err := oracleCapture(demands, sources, keys, nil)
		expectOracleCapture(t, got, oracleCaptureResult{}, err)
		_, err = oracleCapture(demands, sources, append(keys, sources[1].key), nil)
		expectOracleError(t, err, "limit-exceeded")
	})

	t.Run("source-result", func(t *testing.T) {
		capture := func(produce func() any) (oracleCaptureResult, error) {
			return oracleCapture([]oracleDemand{{mode: "exhaustive", streams: []string{stream}}}, []oracleProducer{{target, produce}}, []oracleCaptureKey{target}, nil)
		}
		_, err := capture(func() any { return "not a finite sequence" })
		expectOracleError(t, err, "invalid-source-result")
		_, err = capture(func() any { return []any{[]int{1}} })
		expectOracleError(t, err, "invalid-value")
		values := make([]any, oracleBudget+1)
		got, err := capture(func() any { return values[:oracleBudget] })
		expectOracle(t, len(got.collected), 1, err)
		expectOracle(t, len(got.collected[0].values), oracleBudget, nil)
		_, err = capture(func() any { return values })
		expectOracleError(t, err, "limit-exceeded")
	})
}

func TestDescriptionLifecycleReferenceSchedule(t *testing.T) {
	// test_abstract_two_computers_three_actions_execute_without_concrete_inventory
	schedule := []oracleAction{{"a", "increment"}, {"a", "send"}, {"b", "receive"}, {"b", "increment"}, {"b", "send"}, {"a", "receive"}}
	wantState := map[string]int{"a": 2, "b": 2}
	state, trace, err := oracleAbstractRun(schedule, len(schedule), false)
	expectOracle(t, state, wantState, err)
	expectOracle(t, len(trace), 0, nil)
	state, trace, err = oracleAbstractRun(schedule, 256, true)
	expectOracle(t, state, wantState, err)
	wantTrace := []any{
		oracleObject{{"actor", "a"}, {"action", "increment"}, {"before", 0}, {"after", 1}},
		oracleObject{{"actor", "a"}, {"action", "send"}, {"before", 1}, {"after", 1}},
		oracleObject{{"actor", "b"}, {"action", "receive"}, {"before", 0}, {"after", 1}},
		oracleObject{{"actor", "b"}, {"action", "increment"}, {"before", 1}, {"after", 2}},
		oracleObject{{"actor", "b"}, {"action", "send"}, {"before", 2}, {"after", 2}},
		oracleObject{{"actor", "a"}, {"action", "receive"}, {"before", 1}, {"after", 2}},
	}
	expectOracle(t, trace, wantTrace, nil)

	key := oracleCaptureKey{[]string{"abstract"}, "actions"}
	got, err := oracleCapture(
		[]oracleDemand{{mode: "exhaustive", streams: []string{"actions"}, export: true}},
		[]oracleProducer{{key, func() any { return trace }}},
		[]oracleCaptureKey{key}, nil,
	)
	want := []oracleCaptureItem{{key, wantTrace}}
	expectOracleCapture(t, got, oracleCaptureResult{collected: want, exported: want}, err)

	for _, tc := range []struct {
		name     string
		schedule []oracleAction
		limit    int
		code     string
	}{
		{"empty-mailbox", []oracleAction{{"a", "receive"}}, 256, "action-not-enabled"},
		{"full-mailbox", []oracleAction{{"a", "send"}, {"a", "send"}}, 256, "action-not-enabled"},
		{"unknown-action", []oracleAction{{"a", "install-os"}}, 256, "unknown-action"},
		{"unknown-actor", []oracleAction{{"c", "increment"}}, 256, "unknown-action"},
		{"bounded-schedule", schedule, 2, "limit-exceeded"},
		{"bound-before-action", []oracleAction{{"a", "install-os"}}, 0, "limit-exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, runErr := oracleAbstractRun(tc.schedule, tc.limit, true)
			expectOracleError(t, runErr, tc.code)
		})
	}

	zero := []oracleAction{{"b", "increment"}, {"a", "send"}, {"b", "receive"}, {"a", "send"}}
	state, _, err = oracleAbstractRun(zero, 256, false)
	expectOracle(t, state, map[string]int{"a": 0, "b": 0}, err)
}

func TestDescriptionLifecycleReferenceChoiceCases(t *testing.T) {
	open := oracleChoiceOptions{policy: "closed", scopes: []oracleScope{{posture: "open"}}}
	// test_five_linux_boxes_are_exactly_five_with_one_open_scope in
	// implementations/python/tests/test_issue_1201_partial_description.py.
	t.Run("five-boxes", func(t *testing.T) {
		box := oracleRecordOf(oracleRequired("family", oracleAtom{"Linux"}))
		fields := make([]oracleField, 0, 5)
		nodes := make(oracleObject, 0, 5)
		paths := make([][]string, 0, 5)
		facts := make([]oracleFact, 0, 5)
		for _, id := range []string{"box0", "box1", "box2", "box3", "box4"} {
			fields = append(fields, oracleRequired(id, box))
			nodes = append(nodes, oracleMember{id, oracleObject{{"distribution", "Debian"}, {"family", "Linux"}, {"release", "13"}}})
			path := []string{"nodes", id, "distribution"}
			paths = append(paths, path)
			facts = append(facts, oracleKnown(path, "Debian"))
		}
		request := oracleRecordOf(oracleRequired("nodes", oracleRecord{fields: fields, closed: true, universe: "requested-nodes/v1"}))
		realized := oracleObject{{"nodes", nodes}}
		witness, found, err := oracleChoose([]any{request}, []any{realized}, open, oracleBudget)
		expectOracle(t, found, true, err)
		expectOracle(t, witness, realized, nil)
		report, err := oracleReportChoice(witness, paths)
		expectOracle(t, report, oracleChoiceReport{basis: "backend-selected", facts: facts}, err)

		sixth := append(slices.Clone(nodes), oracleMember{"sixth", oracleObject{{"family", "Linux"}}})
		for _, wrong := range []oracleObject{nodes[:4], sixth} {
			got, err := oracleAccepts(request, oracleObject{{"nodes", wrong}}, oracleBudget)
			expectOracle(t, got, false, err)
		}
	})

	// test_kali_ladder_software_presence_and_private_acquisition in
	// implementations/python/tests/test_issue_1201_partial_description.py.
	t.Run("software-ladder-and-private-acquisition", func(t *testing.T) {
		install := oracleRecordOf(oracleRequired("os", oracleAtom{"Kali"}))
		nmap := oracleRecordOf(oracleRequired("name", oracleAtom{"nmap"}), oracleRequired("version", oracleAtom{"7.95"}))
		software := oracleRecordOf(oracleRequired("software", oracleRecordOf(oracleRequired("nmap", nmap))))
		refinement := oracleRecordOf(
			oracleRequired("release", oracleAtom{"2026.3"}),
			oracleRequired("software", oracleRecordOf(
				oracleRequired("curl", oracleRecordOf(oracleRequired("name", oracleAtom{"curl"}))),
				oracleField{identity: "optional", rule: oracleRecordOf(oracleRequired("version", oracleAtom{"1"})), presence: "optional"},
			)),
			oracleRequired("configuration", oracleRecordOf(
				oracleRequired("one", oracleAtom{true}), oracleRequired("two", oracleAtom{2}), oracleRequired("three", oracleAtom{"three"}),
			)),
		)
		selected := oracleObject{
			{"configuration", oracleObject{{"incidental", 4}, {"one", true}, {"three", "three"}, {"two", 2}}},
			{"os", "Kali"}, {"release", "2026.3"},
			{"software", oracleObject{
				{"curl", oracleObject{{"name", "curl"}, {"version", "8"}}},
				{"nmap", oracleObject{{"name", "nmap"}, {"version", "7.95"}}},
			}},
		}
		ladder := []any{install, software, refinement}
		for level := 1; level <= len(ladder); level++ {
			expectOracleChoice(t, ladder[:level], []any{selected}, open, selected, true)
		}

		route := "private-offline-cache"
		offer := append(oracleObject{selected[0], {"internal_route", route}}, selected[1:]...)
		witness, found, err := oracleChoose(ladder[:2], []any{offer}, open, oracleBudget)
		expectOracle(t, found, true, err)
		expectOracle(t, witness, offer, nil)
		paths := [][]string{{"os"}, {"software", "nmap", "version"}}
		report, err := oracleReportChoice(witness, paths)
		expectOracle(t, report, oracleChoiceReport{basis: "backend-selected", facts: []oracleFact{
			oracleKnown(paths[0], "Kali"), oracleKnown(paths[1], "7.95"),
		}}, err)

		profile := "urn:example:repo@1:sha256-fixture"
		private := oracleRecordOf(oracleRequired("repository", oracleRecordOf(
			oracleRequired("identity", oracleAtom{"private-mirror"}), oracleRequired("revision", oracleAtom{3}),
		)))
		private.profile = profile
		rules := []any{oracleRecordOf(oracleRequired("acquisition", private))}
		repository := oracleObject{{"identity", "private-mirror"}, {"revision", 3}}
		realization := oracleObject{{"acquisition", oracleObject{{"repository", repository}}}}
		_, _, err = oracleChoose(rules, []any{realization}, oracleChoiceOptions{policy: "closed"}, oracleBudget)
		expectOracleError(t, err, "unsupported-semantics")
		supported := oracleChoiceOptions{policy: "closed", profiles: []string{profile}}
		expectOracleChoice(t, rules, []any{realization}, supported, realization, true)
		repository[1].value = 4
		expectOracleChoice(t, rules, []any{realization}, supported, nil, false)
	})
}

func TestDescriptionLifecycleReferenceMixedComposition(t *testing.T) {
	// implementations/python/tests/test_sem_234_mixed_composition.py:
	// test_delegated_abstract_completion_and_reporting_use_existing_description_owners
	request := oracleRecordOf(oracleRequired("action", oracleAtom{"inspect"}))
	rules := []any{request}
	concrete := oracleObject{{"action", "inspect"}, {"internal", "private-route"}}
	wrong := oracleObject{{"action", "attack"}, {"internal", "private-route"}}
	open := oracleChoiceOptions{policy: "closed", scopes: []oracleScope{{posture: "open"}}}
	witness, found, err := oracleChoose(rules, []any{wrong, concrete}, open, oracleBudget)
	expectOracle(t, found, true, err)
	expectOracle(t, witness, concrete, nil)
	expectOracleChoice(t, rules, []any{wrong}, open, nil, false)
	paths := [][]string{{"action"}}
	report, err := oracleReportChoice(witness, paths)
	expectOracle(t, report.facts, []oracleFact{oracleKnown(paths[0], "inspect")}, err)

	abstract := oracleObject{{"action", "inspect"}}
	expectOracleChoice(t, rules, []any{abstract}, oracleChoiceOptions{policy: "closed"}, abstract, true)
	universe := []any{abstract, concrete}
	offered := []any{oracleRecordOf(oracleRequired("internal", oracleAtom{"private-route"}))}
	expectOracleMembers(t, rules, universe, 0, 1)
	expectOracleMembers(t, offered, universe, 1)

	key := oracleCaptureKey{[]string{"participant"}, "actions"}
	calls := 0
	producers := []oracleProducer{{key, func() any {
		calls++
		return []any{"inspect"}
	}}}
	supported := []oracleCaptureKey{key}
	got, err := oracleCapture([]oracleDemand{{mode: "none", forbidExperimental: true}}, producers, supported, nil)
	expectOracleCapture(t, got, oracleCaptureResult{}, err)
	expectOracle(t, calls, 0, nil)
	want := []oracleCaptureItem{{key, []any{"inspect"}}}
	got, err = oracleCapture([]oracleDemand{{mode: "exhaustive", streams: []string{"actions"}, retain: true}}, producers, supported, nil)
	expectOracleCapture(t, got, oracleCaptureResult{collected: want, retained: want}, err)
	expectOracle(t, calls, 1, nil)
}
