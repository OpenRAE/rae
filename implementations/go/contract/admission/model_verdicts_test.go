package admission

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

// modelVerdicts is a differential corpus. Each refused document is an accepted
// document of the same contract with a few changes. The Python reference
// models refused it at the named check.
type modelVerdicts struct {
	Documents []json.RawMessage `json:"documents"`
	Accepted  []acceptedModel   `json:"accepted"`
	Refused   []modelRefusal    `json:"refused"`
}

type acceptedModel struct {
	Contract string
	Document int
}

func (a *acceptedModel) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &[]any{&a.Contract, &a.Document})
}

type modelRefusal struct {
	Contract, Check string
	Base            int
	Changes         [][]json.RawMessage
}

func (r *modelRefusal) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &[]any{&r.Contract, &r.Check, &r.Base, &r.Changes})
}

func readModelVerdicts(t *testing.T) modelVerdicts {
	t.Helper()
	file, err := os.Open("testdata/model-verdicts.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	stream, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var verdicts modelVerdicts
	if err := json.NewDecoder(io.LimitReader(stream, 64<<20)).Decode(&verdicts); err != nil {
		t.Fatal(err)
	}
	return verdicts
}

// changedValue replaces or removes one member. It copies each container on the
// path, so the base document stays unchanged.
func changedValue(t *testing.T, v any, path []string, replacement any, remove bool) any {
	t.Helper()
	if len(path) == 0 {
		return replacement
	}
	if rows, ok := v.([]any); ok {
		index, err := strconv.Atoi(path[0])
		if err != nil {
			t.Fatal(err)
		}
		rows = slices.Clone(rows)
		rows[index] = changedValue(t, rows[index], path[1:], replacement, remove)
		return rows
	}
	members := maps.Clone(object(v))
	if remove && len(path) == 1 {
		delete(members, path[0])
	} else {
		members[path[0]] = changedValue(t, members[path[0]], path[1:], replacement, remove)
	}
	return members
}

func (r *modelRefusal) document(t *testing.T, base any) []byte {
	t.Helper()
	for _, change := range r.Changes {
		var path []string
		if err := json.Unmarshal(change[0], &path); err != nil {
			t.Fatal(err)
		}
		var replacement any
		if len(change) == 2 {
			if err := decodeExact(change[1], &replacement); err != nil {
				t.Fatal(err)
			}
		}
		base = changedValue(t, base, path, replacement, len(change) == 1)
	}
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func modelRefusalKind(err error) string {
	switch {
	case err == nil:
		return "admitted"
	case strings.Contains(err.Error(), "context-required"):
		return "context"
	default:
		return "refused"
	}
}

// Go must refuse each document for its own content. An answer that only asks
// for a context does not prove that the local rule exists.
func TestModelRulesMatchIndependentPython(t *testing.T) {
	t.Parallel()
	verdicts := readModelVerdicts(t)
	if len(verdicts.Documents) < 500 || len(verdicts.Refused) < 2000 {
		t.Fatal("model verdict inventory changed", len(verdicts.Documents), len(verdicts.Refused))
	}
	v := boundTestOwner(t)
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 128}
	bases := make([]any, len(verdicts.Documents))
	for index, raw := range verdicts.Documents {
		bases[index] = decodeRuleObject(t, string(raw))
	}
	for _, accepted := range verdicts.Accepted {
		if err := v.CheckPortable(accepted.Contract, verdicts.Documents[accepted.Document], limits); modelRefusalKind(err) == "refused" {
			t.Errorf("%s document %d: %v", accepted.Contract, accepted.Document, err)
		}
	}
	checks := map[string][]modelRefusal{}
	for _, refusal := range verdicts.Refused {
		checks[refusal.Contract] = append(checks[refusal.Contract], refusal)
	}
	for contract, refusals := range checks {
		t.Run(contract, func(t *testing.T) {
			t.Parallel()
			for _, refusal := range refusals {
				raw := refusal.document(t, bases[refusal.Base])
				if kind := modelRefusalKind(v.CheckPortable(contract, raw, limits)); kind != "refused" {
					t.Errorf("%s: %s; changes %s", refusal.Check, kind, refusal.Changes)
				}
			}
		})
	}
}
