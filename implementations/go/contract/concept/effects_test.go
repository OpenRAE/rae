package concept

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/corpus"
)

func alignedEffect(t *testing.T, family string) BindingEffects {
	t.Helper()
	for _, record := range mustLoad(t).AlignmentEffects() {
		if record.Family == family {
			return record
		}
	}
	t.Fatalf("no alignment effect for family %q", family)
	return BindingEffects{}
}

func semanticProfile(t *testing.T) validation.Value {
	t.Helper()
	source, err := corpus.Open()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := fs.ReadFile(source, "profiles/semantic/reference-stack-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := schemas(t).Validate(semanticProfileContract, raw, ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

// SEM-217: an adopted family is equivalent to the reviewed external meaning.
func TestAdoptedFamilyAnnotatesAndAligns(t *testing.T) {
	assets := alignedEffect(t, "assets")
	if diff := cmp.Diff([]BindingEffect{Aligns, Annotates}, assets.Effects); diff != "" {
		t.Errorf("effects differ (-want +got):\n%s", diff)
	}
	if assets.Provenance != "adopted" || len(assets.Divergences) != 0 {
		t.Errorf("provenance %q, divergences %v; want an adopted family without divergence", assets.Provenance, assets.Divergences)
	}
	if !slices.Contains(assets.ExternalTypes, "observable:Computer") || assets.ReviewScope == "" || assets.Authority == "" || assets.AuthorityReference == "" {
		t.Errorf("record %+v does not keep its reviewed authority", assets)
	}
}

// SEM-217: an adapted family narrows the external meaning and lists each divergence.
func TestAdaptedFamilyAnnotatesAndRefines(t *testing.T) {
	relationships := alignedEffect(t, "relationships")
	if diff := cmp.Diff([]BindingEffect{Annotates, Refines}, relationships.Effects); diff != "" {
		t.Errorf("effects differ (-want +got):\n%s", diff)
	}
	if relationships.Provenance != "adapted" || len(relationships.Divergences) == 0 {
		t.Errorf("provenance %q, divergences %v; want an adapted family with divergences", relationships.Provenance, relationships.Divergences)
	}
}

func TestAlignmentEffectsAreIndependentCopies(t *testing.T) {
	authority := mustLoad(t)
	authority.AlignmentEffects()[0].Effects[0] = "changed"
	authority.AlignmentEffects()[0].ExternalTypes[0] = "changed"
	first := authority.AlignmentEffects()[0]
	if first.Effects[0] == "changed" || first.ExternalTypes[0] == "changed" {
		t.Error("the records share state with the authority")
	}
}

// SEM-217: only a required binding of a governed surface constrains it.
func TestRequiredProfileBindingsConstrainTheirSurface(t *testing.T) {
	authority, profile := mustLoad(t), semanticProfile(t)
	records, err := authority.RequiredBindingEffects(profile, "execution")
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(records, func(r BindingEffects) bool {
		return r.Scope == "capabilities.provisioner.supported_node_types"
	})
	if index < 0 {
		t.Fatalf("records = %+v; want the provisioner node types", records)
	}
	want := BindingEffects{
		Surface: "semantic-profile:reference-stack-v1:execution", Scope: "capabilities.provisioner.supported_node_types",
		Family: "assets", Effects: []BindingEffect{Constrains},
	}
	if diff := cmp.Diff(want, records[index]); diff != "" {
		t.Errorf("record differs (-want +got):\n%s", diff)
	}
	if records, err = authority.RequiredBindingEffects(profile, "authoring"); err != nil || len(records) != 0 {
		t.Errorf("authoring records = %+v, error %v; want none", records, err)
	}
	if _, err = authority.RequiredBindingEffects(profile, "deployment"); !isInvalidInput(err) {
		t.Errorf("unknown phase error = %v; want an InvalidInput fault", err)
	}
	if _, err = authority.RequiredBindingEffects(validation.Value{}, "execution"); !isInvalidInput(err) {
		t.Errorf("unadmitted profile error = %v; want an InvalidInput fault", err)
	}
}

func isInvalidInput(err error) bool {
	category, ok := fault.CategoryOf(err)
	return ok && category == fault.InvalidInput
}

func TestAlignmentMustAgreeWithTheConceptFamilies(t *testing.T) {
	source, err := corpus.Open()
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for _, file := range packagedFiles() {
		raw, err := fs.ReadFile(source, file.Path)
		if err != nil {
			t.Fatal(err)
		}
		files[file.Path] = &fstest.MapFile{Data: raw}
	}
	original := string(files[pathAlignment].Data)
	for name, edit := range map[string][2]string{
		"unknown family":      {`"assets": {`, `"unknown-family": {`},
		"provenance mismatch": {`"provenance": "adapted"`, `"provenance": "adopted"`},
	} {
		t.Run(name, func(t *testing.T) {
			changed := strings.Replace(original, edit[0], edit[1], 1)
			if changed == original {
				t.Fatal("the edit does not match the alignment")
			}
			files[pathAlignment] = &fstest.MapFile{Data: []byte(changed)}
			_, err := load(files, schemas(t))
			if category, ok := fault.CategoryOf(err); !ok || category != fault.Operational {
				t.Errorf("load() error = %v; want an Operational fault", err)
			}
		})
	}
}
