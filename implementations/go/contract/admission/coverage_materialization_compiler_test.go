package admission

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

type scriptedMaterializationCompiler struct {
	MaterializationCompiler

	compile func(MaterializationCompileRequest) (MaterializationCompilation, error)
}

func (c scriptedMaterializationCompiler) CompileMaterialization(request MaterializationCompileRequest) (MaterializationCompilation, error) {
	return c.compile(request)
}

func TestMaterializationCompilerChecksSourceAndProtectsPredecessor(t *testing.T) {
	owner := boundTestOwner(t)
	fixture := materializationInventoryCases(t)[0]
	for _, test := range []struct {
		name     string
		mutate   func(MaterializationCompileRequest, MaterializationCompilation) (MaterializationCompilation, error)
		succeeds bool
	}{
		{"unchanged", func(_ MaterializationCompileRequest, result MaterializationCompilation) (MaterializationCompilation, error) {
			return result, nil
		}, true},
		{"owner refusal", func(_ MaterializationCompileRequest, _ MaterializationCompilation) (MaterializationCompilation, error) {
			return MaterializationCompilation{}, errors.New("private owner failure")
		}, false},
		{"conflicting digest", func(_ MaterializationCompileRequest, result MaterializationCompilation) (MaterializationCompilation, error) {
			result.SourceSHA256 = digest.SHA256([]byte("other source"))
			return result, nil
		}, false},
		{"rewritten source", func(request MaterializationCompileRequest, result MaterializationCompilation) (MaterializationCompilation, error) {
			request.Source[0] ^= 1
			return result, nil
		}, false},
		{"rewritten predecessor", func(request MaterializationCompileRequest, result MaterializationCompilation) (MaterializationCompilation, error) {
			request.Predecessor[0] ^= 1
			return result, nil
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			context := materializationInventoryTestFixture(t, owner, fixture)
			predecessor := bytes.Clone(fixture.Predecessor)
			request := MaterializationCompileRequest{
				ContractID: termMaterializedScenarioV1, Source: context.snapshot.Submission,
				Plan: context.snapshot.Plan, Predecessor: context.snapshot.Predecessor,
			}
			compiler := scriptedMaterializationCompiler{compile: func(input MaterializationCompileRequest) (MaterializationCompilation, error) {
				return test.mutate(input, context.current)
			}}
			result, err := owner.materializationCompile(compiler, request)
			if (err == nil) != test.succeeds || (result != nil) != test.succeeds || err != nil && strings.Contains(err.Error(), "private owner") {
				t.Fatalf("unexpected compiler admission result: %v", err)
			}
			if !bytes.Equal(request.Predecessor, predecessor) || string(request.Source) != fixture.Submission {
				t.Fatal("compiler changed the caller's source or protected predecessor")
			}
		})
	}
}

func TestMaterializationCompilerRejectsInvalidOwnerProjections(t *testing.T) {
	owner := boundTestOwner(t)
	fixture := materializationInventoryCases(t)[0]
	context := materializationInventoryTestFixture(t, owner, fixture)
	request := MaterializationCompileRequest{
		ContractID: termMaterializedScenarioV1, Source: context.snapshot.Submission,
		Plan: context.snapshot.Plan, Predecessor: context.snapshot.Predecessor,
	}
	for _, test := range []struct {
		name   string
		mutate func(*MaterializationCompilation)
	}{
		{"malformed supplied document", func(data *MaterializationCompilation) { data.Document = []byte(`[]`) }},
		{"malformed full document", func(data *MaterializationCompilation) { data.FullDocument = []byte(`[]`) }},
		{"malformed resource", func(data *MaterializationCompilation) { data.Resources = [][]byte{[]byte(`{"address":"no-model"}`)} }},
		{"duplicate resource", func(data *MaterializationCompilation) {
			data.Resources = [][]byte{data.Resources[0], data.Resources[0]}
		}},
		{"noncanonical collection pointer", func(data *MaterializationCompilation) {
			data.CollectionIdentities = map[string][]string{"/nodes/~2": {"name"}}
		}},
		{"oversized collection identity", func(data *MaterializationCompilation) {
			data.CollectionIdentities = map[string][]string{"/nodes": {"a", "b", "c", "d", "e", "f", "g", "h", "i"}}
		}},
		{"malformed realization requirement", func(data *MaterializationCompilation) { data.RealizationRequirements = [][]byte{[]byte(`[]`)} }},
		{"malformed node collection", func(data *MaterializationCompilation) { data.NodeCollection = []byte(`{}`) }},
		{"malformed node concern", func(data *MaterializationCompilation) {
			data.NodeConcerns = map[string][][]byte{"provision.node.host": {[]byte(`[]`)}}
		}},
		{"malformed prepared requirement", func(data *MaterializationCompilation) {
			data.PreparedNodeRequirements = map[string][][]byte{"provision.node.host": {[]byte(`[]`)}}
		}},
		{"oversized prepared address", func(data *MaterializationCompilation) {
			data.PreparedNodeRequirements = map[string][][]byte{strings.Repeat("a", 4097): nil}
		}},
		{"oversized selection pointer", func(data *MaterializationCompilation) {
			data.OrdinarySelections = map[string]string{"/" + strings.Repeat("a", 4096): "field"}
		}},
		{"duplicate child presence", func(data *MaterializationCompilation) {
			data.NodePresence = map[string]map[string][]string{"host": {"/runtime": {"child", "child"}}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			compiler := scriptedMaterializationCompiler{compile: func(MaterializationCompileRequest) (MaterializationCompilation, error) {
				result := fixture.Current.compilation()
				test.mutate(&result)
				return result, nil
			}}
			if result, err := owner.materializationCompile(compiler, request); err == nil || result != nil {
				t.Fatal("invalid compiler output became a trusted projection")
			}
		})
	}
}

func TestMaterializationCompilerRejectsUnsupportedPhaseBeforeCallingOwner(t *testing.T) {
	owner := boundTestOwner(t)
	compiler := scriptedMaterializationCompiler{compile: func(MaterializationCompileRequest) (MaterializationCompilation, error) {
		t.Fatal("invalid request reached the compiler owner")
		return MaterializationCompilation{}, nil
	}}
	for _, request := range []MaterializationCompileRequest{
		{ContractID: termMaterializedScenarioV1},
		{ContractID: termRuntimeSnapshotV1, Source: json.RawMessage(`{}`)},
	} {
		if result, err := owner.materializationCompile(compiler, request); err == nil || result != nil {
			t.Fatal("invalid compile request was admitted")
		}
	}
}
