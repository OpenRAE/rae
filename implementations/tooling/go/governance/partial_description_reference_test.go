package governance

import (
	"bytes"
	"encoding/json"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func oracleRequired(identity string, rule any) oracleField {
	return oracleField{identity: identity, rule: rule, presence: "required"}
}

func oracleRecordOf(fields ...oracleField) oracleRecord {
	return oracleRecord{fields: fields}
}

func expectOracle(t *testing.T, got, want any, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected oracle error: %v", err)
	}
	owned := cmp.AllowUnexported(
		oracleRecord{}, oracleField{}, oracleMember{}, oracleFact{}, oracleChoiceReport{},
		oracleCaptureKey{}, oracleCaptureItem{},
	)
	if diff := cmp.Diff(want, got, owned); diff != "" {
		t.Fatalf("oracle result mismatch (-want +got):\n%s", diff)
	}
}

func expectOracleError(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil || err.Error() != code {
		t.Fatalf("oracle error = %v, want %q", err, code)
	}
}

func expectOracleChoice(t *testing.T, rules, offered []any, options oracleChoiceOptions, want any, found bool) {
	t.Helper()
	got, ok, err := oracleChoose(rules, offered, options, oracleBudget)
	expectOracle(t, ok, found, err)
	expectOracle(t, got, want, err)
}

func expectOracleMembers(t *testing.T, rules, universe []any, want ...int) {
	t.Helper()
	got, err := oracleDenotation(rules, universe, oracleBudget)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("oracle denotation = %v, %v, want %v", got, err, want)
	}
}

// Regression cases in implementations/python/tests/test_issue_1201_partial_description.py.
func TestPartialDescriptionReferenceMembership(t *testing.T) {
	version := oracleRecordOf(oracleRequired("version", oracleAtom{"7.95"}))
	software := oracleRecordOf(oracleRequired("nmap", version))
	request := oracleRecordOf(oracleRequired("os", oracleAtom{"Kali"}), oracleRequired("software", software))
	good := oracleObject{
		{"os", "Kali"},
		{"software", oracleObject{{"curl", oracleObject{{"version", "8"}}}, {"nmap", oracleObject{{"version", "7.95"}}}}},
	}
	wrong := slices.Clone(good)
	wrong[0].value = "Debian"
	closed := oracleChoiceOptions{policy: "closed"}
	open := oracleChoiceOptions{policy: "closed", scopes: []oracleScope{{posture: "open"}}}

	// test_inherited_open_does_not_weaken_an_exact_sibling
	t.Run("inherited-open", func(t *testing.T) {
		expectOracleChoice(t, []any{request}, []any{wrong, good}, open, good, true)
		expectOracleChoice(t, []any{request}, []any{wrong}, open, nil, false)
		expectOracleChoice(t, []any{request}, []any{good}, closed, nil, false)
		got, err := oracleAccepts(request, good, oracleBudget)
		expectOracle(t, got, true, err)
		gotPosture, err := oraclePosture([]string{"software", "curl", "version"}, open.scopes, closed.policy)
		expectOracle(t, gotPosture, "open", err)
	})

	// test_optional_presence_is_conditional_and_absence_is_not_unknown
	optional := oracleRecordOf(oracleField{identity: "nmap", rule: version, presence: "optional"})
	forbidden := oracleRecordOf(oracleField{identity: "nmap", rule: oracleRecord{}, presence: "absent"})
	// test_closure_names_a_universe_and_does_not_close_the_machine
	closedSoftware := oracleRecord{fields: []oracleField{oracleRequired("nmap", oracleRecord{})}, closed: true, universe: "modeled-software/v1"}
	closure := oracleRecordOf(oracleRequired("software", closedSoftware))
	// test_stable_identity_duplicate_rejection_and_typed_atoms
	identities := oracleRecordOf(oracleRequired("alpha", oracleAtom{1}), oracleRequired("beta", oracleAtom{2}))
	for _, tc := range []struct {
		name  string
		rule  any
		value any
		want  bool
	}{
		{"optional-omitted", optional, oracleObject{}, true},
		{"optional-matches", optional, oracleObject{{"nmap", oracleObject{{"version", "7.95"}}}}, true},
		{"optional-mismatch", optional, oracleObject{{"nmap", oracleObject{{"version", "7.94"}}}}, false},
		{"optional-null-mismatch", optional, oracleObject{{"nmap", nil}}, false},
		{"forbidden-omitted", forbidden, oracleObject{}, true},
		{"forbidden-present", forbidden, oracleObject{{"nmap", oracleObject{}}}, false},
		{"forbidden-null", forbidden, oracleObject{{"nmap", nil}}, false},
		{"required-omitted", software, oracleObject{}, false},
		{"required-null", oracleRecordOf(oracleRequired("value", oracleAtom{nil})), oracleObject{{"value", nil}}, true},
		{"closed-software-open-machine", closure, oracleObject{{"software", oracleObject{{"nmap", oracleObject{}}}}, {"incidental_dependencies", oracleObject{{"libc", "6"}}}}, true},
		{"closed-software-extra", closure, oracleObject{{"software", oracleObject{{"nmap", oracleObject{}}, {"curl", oracleObject{}}}}}, false},
		{"reordered-identities", identities, oracleObject{{"beta", 2}, {"alpha", 1}}, true},
		{"swapped-values", identities, oracleObject{{"alpha", 2}, {"beta", 1}}, false},
		{"boolean-is-not-integer", oracleAtom{1}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := oracleAccepts(tc.rule, tc.value, oracleBudget)
			expectOracle(t, got, tc.want, err)
		})
	}

	t.Run("structural-errors", func(t *testing.T) {
		for _, tc := range []struct {
			rule  any
			value any
			code  string
		}{
			{oracleRecord{fields: closedSoftware.fields, closed: true}, oracleObject{}, "closure-universe-required"},
			{oracleRecordOf(oracleRequired("same", oracleAtom{1}), oracleRequired("same", oracleAtom{2})), oracleObject{}, "duplicate-identity"},
			{oracleRecordOf(oracleRequired("", oracleAtom{1})), oracleObject{}, "invalid-identity"},
			{oracleRecordOf(oracleField{identity: "present", rule: oracleAtom{1}, presence: "unknown"}), oracleObject{}, "invalid-presence"},
			{oracleAtom{oracleObject{}}, 0, "invalid-atom"},
			{false, 0, "invalid-rule"},
			{oracleAtom{1}, []int{1}, "invalid-value"},
			{oracleRecord{}, oracleObject{{"", 1}}, "invalid-identity"},
			{oracleRecord{}, oracleObject{{"bad", []int{1}}, {"", 0}}, "invalid-value"},
			{oracleRecord{}, oracleObject{{"", 0}, {"bad", []int{1}}}, "invalid-identity"},
		} {
			_, err := oracleAccepts(tc.rule, tc.value, oracleBudget)
			expectOracleError(t, err, tc.code)
		}
	})
}

func TestPartialDescriptionReferenceConjunction(t *testing.T) {
	// test_one_supported_witness_does_not_prove_universal_support
	t.Run("witness-versus-universal-support", func(t *testing.T) {
		request := oracleRecordOf(oracleRequired("os", oracleAtom{"Kali", "Debian"}))
		universe := []any{oracleObject{{"os", "Kali"}}, oracleObject{{"os", "Debian"}}, oracleObject{{"os", "Windows"}}}
		expectOracleMembers(t, []any{request}, universe, 0, 1)
		expectOracleMembers(t, []any{oracleRecordOf(oracleRequired("os", oracleAtom{"Kali"}))}, universe, 0)
		expectOracleChoice(t, []any{request}, universe[:1], oracleChoiceOptions{policy: "closed"}, universe[0], true)
		impossible := []any{request, oracleRecordOf(oracleRequired("os", oracleAtom{"Windows"}))}
		expectOracleMembers(t, impossible, universe)
		expectOracleChoice(t, impossible, universe, oracleChoiceOptions{policy: "closed"}, nil, false)
	})

	// test_conjunction_algebra_and_normalization_over_an_exhaustive_small_universe
	t.Run("finite-algebra", func(t *testing.T) {
		universe := []any{
			oracleObject{{"x", 0}, {"y", 0}}, oracleObject{{"x", 0}, {"y", 1}}, oracleObject{{"x", 0}, {"y", 2}},
			oracleObject{{"x", 1}, {"y", 0}}, oracleObject{{"x", 1}, {"y", 1}}, oracleObject{{"x", 1}, {"y", 2}},
			oracleObject{{"x", 2}, {"y", 0}}, oracleObject{{"x", 2}, {"y", 1}}, oracleObject{{"x", 2}, {"y", 2}},
		}
		rules := []any{
			oracleRecordOf(oracleRequired("x", oracleAtom{0, 1})),
			oracleRecordOf(oracleRequired("y", oracleAtom{1, 2})),
			oracleRecordOf(oracleRequired("x", oracleAtom{1})),
		}
		members := [][]int{{0, 1, 2, 3, 4, 5}, {1, 2, 4, 5, 7, 8}, {3, 4, 5}}
		for ai, a := range rules {
			want := members[ai]
			expectOracleMembers(t, []any{a}, universe, want...)
			expectOracleMembers(t, []any{a, a}, universe, want...)
			normalized, err := oracleNormalize(a)
			expectOracle(t, normalized, a, err)
			expectOracleMembers(t, []any{normalized}, universe, want...)
			for bi, b := range rules {
				both := oracleIntersect(want, members[bi])
				expectOracleMembers(t, []any{a, b}, universe, both...)
				expectOracleMembers(t, []any{b, a}, universe, both...)
				for ci, c := range rules {
					expectOracleMembers(t, []any{a, b, c}, universe, oracleIntersect(both, members[ci])...)
				}
			}
		}

		reordered := oracleRecordOf(oracleRequired("y", oracleAtom{2}), oracleRequired("x", oracleAtom{1}))
		canonical := oracleRecordOf(oracleRequired("x", oracleAtom{1}), oracleRequired("y", oracleAtom{2}))
		got, err := oracleNormalize(reordered)
		expectOracle(t, got, canonical, err)
		got, err = oracleNormalize(canonical)
		expectOracle(t, got, canonical, err)
	})

	// test_world_round_trip_and_domain_budget_preserve_type_sensitive_meaning
	t.Run("typed-round-trip", func(t *testing.T) {
		worlds := []any{
			oracleObject{{"value", true}}, oracleObject{{"value", 1}}, oracleObject{{"value", nil}}, oracleObject{{"value", "1"}},
		}
		rule := oracleRecordOf(oracleRequired("value", oracleAtom{true}))
		expectOracleMembers(t, []any{rule}, worlds, 0)
		roundTrip := oracleJSONRoundTrip(t, []map[string]any{{"value": true}, {"value": 1}, {"value": nil}, {"value": "1"}})
		normalized, err := oracleNormalize(rule)
		expectOracle(t, normalized, rule, err)
		expectOracleMembers(t, []any{normalized}, roundTrip, 0)
		normalized, err = oracleNormalize(oracleAtom{"1", 2, true, 10, true, nil, false, 1})
		want := oracleAtom{nil, false, true, 1, 10, 2, "1"}
		expectOracle(t, normalized, want, err)
		normalized, err = oracleNormalize(normalized)
		expectOracle(t, normalized, want, err)
	})
}

func oracleJSONRoundTrip(t *testing.T, worlds []map[string]any) []any {
	t.Helper()
	envelope, err := json.Marshal(worlds)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(envelope))
	decoder.UseNumber()
	var decoded []map[string]any
	if err := decoder.Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	result := make([]any, len(decoded))
	for index, world := range decoded {
		value := world["value"]
		if number, ok := value.(json.Number); ok {
			integer, err := strconv.Atoi(number.String())
			if err != nil {
				t.Fatal(err)
			}
			value = integer
		}
		result[index] = oracleObject{{"value", value}}
	}
	return result
}

func oracleIntersect(left, right []int) []int {
	var result []int
	for _, index := range left {
		if slices.Contains(right, index) {
			result = append(result, index)
		}
	}
	return result
}

func TestPartialDescriptionReferenceScopeAndChoice(t *testing.T) {
	// test_defaults_are_lexical_not_conjunction_or_input_order
	t.Run("lexical-defaults", func(t *testing.T) {
		scopes := []oracleScope{{posture: "open"}, {[]string{"a"}, "closed"}, {[]string{"a", "b"}, ""}}
		got, err := oraclePosture([]string{"a", "b", "c"}, scopes, "closed")
		expectOracle(t, got, "closed", err)
		slices.Reverse(scopes)
		got, err = oraclePosture([]string{"sibling"}, scopes, "closed")
		expectOracle(t, got, "open", err)
		got, err = oraclePosture([]string{"ab"}, scopes, "closed")
		expectOracle(t, got, "open", err)
		got, err = oraclePosture([]string{"a", "b"}, nil, "open")
		expectOracle(t, got, "open", err)
		_, err = oraclePosture(nil, []oracleScope{{posture: "open"}, {[]string{}, "closed"}}, "closed")
		expectOracleError(t, err, "duplicate-scope")
		_, err = oraclePosture(nil, nil, "inherit")
		expectOracleError(t, err, "invalid-policy")
		_, err = oraclePosture(nil, []oracleScope{{[]string{"unused"}, "inherit"}}, "closed")
		expectOracleError(t, err, "invalid-posture")
	})

	// test_conjoined_explicit_fields_authorize_each_other_without_opening_extras
	t.Run("declared-in-either-conjunct", func(t *testing.T) {
		rules := []any{oracleRecordOf(oracleRequired("x", oracleAtom{1})), oracleRecordOf(oracleRequired("y", oracleAtom{2}))}
		candidate := oracleObject{{"y", 2}, {"x", 1}}
		canonical := oracleObject{{"x", 1}, {"y", 2}}
		options := oracleChoiceOptions{policy: "closed"}
		expectOracleChoice(t, rules, []any{candidate}, options, canonical, true)
		expectOracleChoice(t, rules, []any{append(slices.Clone(candidate), oracleMember{"z", 3})}, options, nil, false)
	})

	// test_scope_applies_inside_an_undeclared_descendant
	t.Run("undeclared-descendant", func(t *testing.T) {
		options := oracleChoiceOptions{policy: "closed", scopes: []oracleScope{
			{posture: "open"}, {[]string{"runtime", "files"}, "closed"},
		}}
		candidate := oracleObject{{"runtime", oracleObject{{"files", oracleObject{{"added", "x"}}}}}}
		expectOracleChoice(t, []any{oracleRecord{}}, []any{candidate}, options, nil, false)
	})

	// test_null_witness_is_distinct_from_no_supported_choice
	t.Run("null-witness", func(t *testing.T) {
		options := oracleChoiceOptions{policy: "closed"}
		expectOracleChoice(t, []any{oracleAtom{nil}}, []any{nil}, options, nil, true)
		expectOracleChoice(t, []any{oracleAtom{nil}}, []any{"wrong"}, options, nil, false)
	})

	t.Run("canonical-copy", func(t *testing.T) {
		inner := oracleObject{{"b", 2}, {"a", 1}}
		offer := oracleObject{{"inner", inner}}
		want := oracleObject{{"inner", oracleObject{{"a", 1}, {"b", 2}}}}
		got, found, err := oracleChoose(nil, []any{offer}, oracleChoiceOptions{policy: "open"}, oracleBudget)
		expectOracle(t, found, true, err)
		expectOracle(t, got, want, err)
		inner[0].value = -1
		expectOracle(t, got, want, nil)
	})

	// test_non_cyber_typed_domain_uses_the_same_recursive_relation
	t.Run("greenhouse", func(t *testing.T) {
		greenhouse := oracleRecordOf(
			oracleRequired("crop", oracleAtom{"tomato"}),
			oracleRequired("temperature", oracleAtom{18, 19, 20}),
			oracleRequired("irrigation", oracleRecordOf(oracleRequired("enabled", oracleAtom{true}))),
		)
		candidate := oracleObject{{"crop", "tomato"}, {"irrigation", oracleObject{{"enabled", true}, {"supplier", "private"}}}, {"temperature", 19}}
		options := oracleChoiceOptions{policy: "closed", scopes: []oracleScope{{posture: "open"}}}
		expectOracleChoice(t, []any{greenhouse}, []any{candidate}, options, candidate, true)
		wrong := slices.Clone(candidate)
		wrong[2].value = 21
		got, err := oracleAccepts(greenhouse, wrong, oracleBudget)
		expectOracle(t, got, false, err)
	})
}

func TestPartialDescriptionReferenceBounds(t *testing.T) {
	// test_cycles_missing_references_and_budgets_are_not_empty_sets
	leaf := oracleAtom{"ok"}
	t.Run("reference", func(t *testing.T) {
		defs := map[string]any{"a": "b", "b": leaf}
		got, err := oracleResolveReference("a", defs, 2)
		expectOracle(t, got, leaf, err)
		got, err = oracleResolveReference("b", defs, 1)
		expectOracle(t, got, leaf, err)
		_, err = oracleResolveReference("a", defs, 1)
		expectOracleError(t, err, "limit-exceeded")
		_, err = oracleResolveReference("a", map[string]any{"a": "b", "b": "a"}, 3)
		expectOracleError(t, err, "reference-cycle")
		_, err = oracleResolveReference("a", nil, 1)
		expectOracleError(t, err, "unknown-reference")
		_, err = oracleResolveReference("a", map[string]any{"a": false}, 1)
		expectOracleError(t, err, "invalid-rule")
	})
	t.Run("work", func(t *testing.T) {
		got, err := oracleAccepts(leaf, "ok", 5)
		expectOracle(t, got, true, err)
		_, err = oracleAccepts(leaf, "ok", 4)
		expectOracleError(t, err, "limit-exceeded")
		_, err = oracleAccepts(oracleRecordOf(oracleRequired("a", oracleRecordOf(oracleRequired("b", oracleAtom{1})))), oracleObject{{"a", oracleObject{{"b", 1}}}}, 2)
		expectOracleError(t, err, "limit-exceeded")
		// test_world_round_trip_and_domain_budget_preserve_type_sensitive_meaning
		_, err = oracleAccepts(oracleAtom{0, 1, 2}, 2, 8)
		expectOracleError(t, err, "limit-exceeded")
		_, err = oracleDenotation([]any{leaf}, []any{"ok", "no"}, 1)
		expectOracleError(t, err, "limit-exceeded")
		members, err := oracleDenotation([]any{leaf}, []any{"ok", "no"}, 8)
		expectOracle(t, members, []int{0}, err)
		_, err = oracleDenotation([]any{leaf}, []any{"ok", "no"}, 7)
		expectOracleError(t, err, "limit-exceeded")
		options := oracleChoiceOptions{policy: "closed"}
		gotValue, found, err := oracleChoose([]any{leaf}, []any{"ok"}, options, 6)
		expectOracle(t, found, true, err)
		expectOracle(t, gotValue, "ok", err)
		_, _, err = oracleChoose([]any{leaf}, []any{"ok"}, options, 5)
		expectOracleError(t, err, "limit-exceeded")
	})
	t.Run("depth", func(t *testing.T) {
		var rule any = leaf
		var world any = "ok"
		for range 32 {
			rule = oracleRecordOf(oracleRequired("child", rule))
			world = oracleObject{{"child", world}}
		}
		got, err := oracleAccepts(rule, world, oracleBudget)
		expectOracle(t, got, true, err)
		_, err = oracleAccepts(oracleRecordOf(oracleRequired("child", rule)), world, oracleBudget)
		expectOracleError(t, err, "limit-exceeded")
		_, err = oracleAccepts(oracleRecord{}, oracleObject{{"child", world}}, oracleBudget)
		expectOracleError(t, err, "limit-exceeded")
	})
	t.Run("direct-input-shapes", func(t *testing.T) {
		// test_source_and_model_budgets_include_direct_input_shapes in
		// test_issue_1201_description_lifecycle.py also calls accepts directly.
		identity := strings.Repeat("é", 256)
		oversizedIdentity := identity + "é"
		validText := strings.Repeat("é", 4096)
		validInteger := new(big.Int).Lsh(big.NewInt(1), 255)
		for _, value := range []any{validText, validInteger, new(big.Int).Neg(validInteger)} {
			rule := oracleRecordOf(oracleRequired(identity, oracleAtom{value}))
			got, err := oracleAccepts(rule, oracleObject{{identity, value}}, oracleBudget)
			expectOracle(t, got, true, err)
		}
		for _, oversized := range []any{validText + "é", new(big.Int).Lsh(big.NewInt(1), 256), new(big.Int).Lsh(big.NewInt(1), 300)} {
			_, err := oracleAccepts(oracleAtom{oversized}, "short", oracleBudget)
			expectOracleError(t, err, "limit-exceeded")
			_, err = oracleAccepts(oracleAtom{1}, oversized, oracleBudget)
			expectOracleError(t, err, "limit-exceeded")
		}
		_, err := oracleAccepts(oracleRecordOf(oracleRequired(oversizedIdentity, leaf)), oracleObject{}, oracleBudget)
		expectOracleError(t, err, "invalid-identity")
		_, err = oracleAccepts(oracleRecord{}, oracleObject{{oversizedIdentity, "ok"}}, oracleBudget)
		expectOracleError(t, err, "invalid-identity")
	})
	t.Run("scope-count", func(t *testing.T) {
		scopes := make([]oracleScope, 257)
		for i := range scopes {
			scopes[i] = oracleScope{[]string{string(rune('一' + i))}, "open"}
		}
		got, err := oraclePosture(nil, scopes[:256], "closed")
		expectOracle(t, got, "closed", err)
		_, err = oraclePosture(nil, scopes, "closed")
		expectOracleError(t, err, "limit-exceeded")
	})
}
