package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func nativeJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestNativeCommandPreservesFailureProtocol(t *testing.T) {
	raw := nativeJSON(t, map[string]observation{"local": nativeObservation(t)})
	for _, spec := range []struct {
		name      string
		cancelled bool
		args      []string
		input     io.Reader
		out       io.Writer
		status    int
	}{
		{"unknown operation", false, []string{"private-value"}, strings.NewReader(""), io.Discard, 2},
		{"input failure", false, nil, iotest.ErrReader(errors.New("private-value")), io.Discard, 2},
		{"cancelled validation", true, nil, bytes.NewReader(raw), io.Discard, 1},
		{"output failure", false, nil, bytes.NewReader(raw), refusedOutput{}, 1},
		{"cancelled recording", true, []string{"record"}, strings.NewReader(""), io.Discard, 1},
		{"record output failure", false, []string{"record"}, strings.NewReader(""), refusedOutput{}, 1},
	} {
		t.Run(spec.name, func(t *testing.T) {
			var diagnostic bytes.Buffer
			caseCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if spec.cancelled {
				cancel()
			}
			if status := command(caseCtx, spec.args, spec.input, spec.out, &diagnostic); status != spec.status {
				t.Fatalf("exit status %d, want %d", status, spec.status)
			}
			if strings.Contains(diagnostic.String(), "private-value") {
				t.Fatal("private input or I/O error escaped into diagnostics")
			}
		})
	}
	row, ok := object(raw)["local"].(map[string]any)
	if !ok {
		t.Fatal("fixture observation is not an object")
	}
	row["events"] = []any{map[string]any{"ordinal": json.Number("1.5")}}
	if status := command(t.Context(), nil, bytes.NewReader(nativeJSON(t, map[string]any{"local": row})), io.Discard, io.Discard); status != 2 {
		t.Fatal("fractional nested witness ordinal was accepted", status)
	}
}

type refusedOutput struct{}

func (refusedOutput) Write([]byte) (int, error) { return 0, errors.New("private-value") }

func TestNativeCarrierAndCommitBoundariesRejectCorruption(t *testing.T) {
	base := committedObservation(t)
	const id = "f4a89026-2e45-429a-9655-1e178c8c76b4"
	for _, spec := range []struct {
		name, issue string
		carrier     bool
		edit        func(*observation)
	}{
		{"history removed", "history-prefix-changed", false, func(o *observation) {
			before := object(o.Before)
			before[termParticipantCrossingHistory] = map[string]any{o.Binding.Participant: []any{map[string]any{}}}
			o.Before = nativeJSON(t, before)
		}},
		{"control changed", "control-change-outside-carrier", true, func(o *observation) {
			after := object(o.After)
			after[termParticipantControlHistory] = map[string]any{o.Binding.Participant: []any{map[string]any{}}}
			o.After = nativeJSON(t, after)
		}},
		{"multiple operations", "additional-operation-outside-carrier", true, func(o *observation) {
			for _, key := range []string{"68e77781-6e9a-4468-a042-80c0f1cb953b", "91d5bd79-6c8c-4345-8bac-0575bb628fd6"} {
				o.RecordsAfter[key] = nativeRecord(t, key, "failed").JSON()
			}
		}},
		{"unowned occurrence", termPartialPublication, false, func(o *observation) {
			o.RecordsAfter = maps.Clone(o.RecordsBefore)
			after := object(o.After)
			after[termParticipantCrossingHistory] = map[string]any{o.Binding.Participant: []any{map[string]any{"occurrence": map[string]any{"stage": "requested"}}}}
			o.After = nativeJSON(t, after)
		}},
		{"foreign record key", termOperationRecordInvalid, false, func(o *observation) {
			o.RecordsAfter["foreign"] = o.RecordsAfter[id]
		}},
		{"malformed commit", termOperationRecordInvalid, false, func(o *observation) { o.Commits[0].Record = json.RawMessage(`{}`) }},
		{"foreign principal", "operation-context-mismatch", false, func(o *observation) { o.Binding.Principal = "foreign" }},
		{"terminal transition", termOperationRecordInvalid, false, func(o *observation) { o.RecordsBefore[id] = nativeRecord(t, id, "succeeded").JSON() }},
		{"unpublished terminal audit", termPartialPublication, false, func(o *observation) { o.Audit = nil }},
		{"invalid run scope", "operation-context-mismatch", false, func(o *observation) { o.Binding.RunScope = "" }},
		{"invalid audit syntax", termPartialPublication, false, func(o *observation) { o.Audit = []auditEvent{{}} }},
		{"accepted absent receipt", "receipt-record-mismatch", false, func(o *observation) { o.RecordsAfter = nil }},
	} {
		t.Run(spec.name, func(t *testing.T) {
			var o observation
			if err := json.Unmarshal(nativeJSON(t, base), &o); err != nil {
				t.Fatal(err)
			}
			spec.edit(&o)
			r, err := observe(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			issues := r.Issues
			if spec.carrier {
				issues = r.CarrierIssues
			}
			if !slices.Contains(issues, spec.issue) {
				t.Fatalf("missing %s: %v", spec.issue, issues)
			}
		})
	}
}

func TestNativeWireRequiresCompleteBindingsAndIntegerCoordinates(t *testing.T) {
	if checkObservationShape(map[string]any{}) == nil {
		t.Fatal("empty inventory accepted")
	}
	if checkObservationFields(map[string]any{}, reflect.TypeFor[observation]()) == nil {
		t.Fatal("missing field accepted")
	}
	o := nativeObservation(t)
	bindingDoc := object(nativeJSON(t, o.Binding))
	for _, edit := range []func(map[string]any){
		func(b map[string]any) { delete(b, "episode") },
		func(b map[string]any) { b["participant"] = "" },
		func(b map[string]any) { b["policy_cuts"] = []any{"cut:old", "cut:old"} },
	} {
		bad := maps.Clone(bindingDoc)
		edit(bad)
		if checkBindingShape(bad) == nil {
			t.Fatal("incomplete or ambiguous binding accepted")
		}
	}
	if checkObservationScalar(json.Number("1.5"), reflect.Int) == nil {
		t.Fatal("fractional integer accepted")
	}
	if _, bad := decodeRecords(nil); bad {
		t.Fatal("empty record inventory rejected")
	}
	if issues := commitHeads(json.RawMessage(`[]`), nativeRecord(t, "f4a89026-2e45-429a-9655-1e178c8c76b4", "failed"), recordParticipant); !slices.Contains(issues, termHistoryIntegrityInvalid) {
		t.Fatal("malformed committed snapshot accepted", issues)
	}
	o.RecordsBefore = nil
	if got := recordIntegrity(t.Context(), o, nil, map[string]provider.OperationRecord{}, nil); len(got) != 0 {
		t.Fatal("empty retained records changed integrity", got)
	}
	if historyHeads(binding.RuntimeSnapshotV1{}, "") != nil {
		t.Fatal("invalid history stream certified empty heads")
	}
}
