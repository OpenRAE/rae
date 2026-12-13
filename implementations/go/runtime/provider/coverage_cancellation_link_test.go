package provider

import (
	"encoding/json"
	"testing"
)

const linkDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

func cancellationLink(t *testing.T, edit func(map[string]any)) []byte {
	t.Helper()
	link := map[string]any{
		"participant_address": "participant.behavior.red-agent", "episode_id": "episode-1", "occurrence_ref": "occurrence-1",
		"disposition": "accepted", "target_kind": "attempt", "target_ref": "attempt-1", "target_revision": 1,
		"target_operation_id": "operation-1", "binding_digest": linkDigest, "prevention_snapshot_revision": nil,
	}
	if edit != nil {
		edit(link)
	}
	raw, err := json.Marshal(link)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCancellationLinksBindTheirTargetAndPublishedHead(t *testing.T) {
	head := "occurrence-1"
	heads := map[string]*string{"participant_control_history:participant.behavior.red-agent": &head}
	unbound := func(kind string) func(map[string]any) {
		return func(link map[string]any) {
			link["target_kind"], link["target_operation_id"], link["binding_digest"] = kind, nil, nil
		}
	}
	for name, test := range map[string]struct {
		heads map[string]*string
		state string
		edit  func(map[string]any)
		valid bool
	}{
		"bound running":         {state: stateRunning, valid: true},
		"running with heads":    {heads: heads, state: stateRunning},
		"running unbound":       {state: stateRunning, edit: unbound("attempt")},
		"published attempt":     {heads: heads, state: stateSucceeded, valid: true},
		"published proposal":    {heads: heads, state: stateSucceeded, edit: unbound("proposal"), valid: true},
		"published decision":    {heads: heads, state: stateSucceeded, edit: func(link map[string]any) { unbound("decision")(link); link["prevention_snapshot_revision"] = 3 }, valid: true},
		"negative prevention":   {heads: heads, state: stateSucceeded, edit: func(link map[string]any) { unbound("decision")(link); link["prevention_snapshot_revision"] = -1 }},
		"unbound action":        {heads: heads, state: stateSucceeded, edit: unbound("admitted-action"), valid: true},
		"bound proposal":        {heads: heads, state: stateSucceeded, edit: func(link map[string]any) { link["target_kind"] = "proposal" }},
		"unknown target kind":   {heads: heads, state: stateSucceeded, edit: unbound("session")},
		"rejected":              {heads: heads, state: stateFailed, edit: func(link map[string]any) { unbound("attempt")(link); link["disposition"] = "rejected" }, valid: true},
		"rejected with binding": {heads: heads, state: stateFailed, edit: func(link map[string]any) { link["disposition"] = "rejected" }},
		"accepted but failed":   {heads: heads, state: stateFailed},
		"other head":            {heads: map[string]*string{"participant_control_history:participant.behavior.red-agent": new("occurrence-2")}, state: stateSucceeded},
		"no head":               {heads: map[string]*string{}, state: stateSucceeded},
		"no participant":        {state: stateRunning, edit: func(link map[string]any) { link["participant_address"] = "" }},
		"zero revision":         {state: stateRunning, edit: func(link map[string]any) { link["target_revision"] = 0 }},
		"fractional revision":   {state: stateRunning, edit: func(link map[string]any) { link["target_revision"] = 1.5 }},
		"unknown member":        {state: stateRunning, edit: func(link map[string]any) { link["extra"] = true }},
		"bad digest":            {state: stateRunning, edit: func(link map[string]any) { link["binding_digest"] = "sha256:ABC" }},
	} {
		if got := validCancellationLink(test.heads, test.state, cancellationLink(t, test.edit)); got != test.valid {
			t.Fatalf("%s: valid = %v, want %v", name, got, test.valid)
		}
	}
}

func TestParticipantProofReferencesAreDistinctBoundedText(t *testing.T) {
	many := make([]string, 257)
	for i := range many {
		many[i] = string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	for name, test := range map[string]struct {
		refs  []string
		valid bool
	}{
		"one":       {refs: []string{"proof-1"}, valid: true},
		"none":      {},
		"too many":  {refs: many},
		"repeated":  {refs: []string{"proof-1", "proof-1"}},
		"empty ref": {refs: []string{""}},
	} {
		if validParticipantProofRefs(test.refs) != test.valid {
			t.Fatalf("%s: wrong decision", name)
		}
	}
}
