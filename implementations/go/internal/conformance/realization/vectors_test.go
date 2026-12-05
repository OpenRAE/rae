package realization

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

type recordedObservation struct {
	Address             string  `json:"address"`
	FieldPath           string  `json:"field_path"`
	Concern             string  `json:"concern"`
	Source              string  `json:"source"`
	Value               any     `json:"value"`
	OperationID         *string `json:"operation_id"`
	ProbeDigest         *string `json:"probe_digest"`
	EnvelopeDigest      *string `json:"envelope_digest"`
	ConfigurationDigest *string `json:"configuration_digest"`
	ObserverVersion     *string `json:"observer_version"`
	Sequence            *int64  `json:"sequence"`
	Origin              string  `json:"origin"`
	BindingVerified     bool    `json:"binding_verified"`
}

type recordedEvidence struct {
	Accounted []string `json:"accounted_operations"`
	Changed   []string `json:"changed_addresses"`
	Expected  []struct {
		Address   string `json:"address"`
		FieldPath string `json:"field_path"`
		Concern   string `json:"concern"`
		Value     any    `json:"value"`
	} `json:"expected_observations"`
	Observations    []recordedObservation `json:"observations"`
	Transformations []struct {
		Address   string `json:"address"`
		Concern   string `json:"concern"`
		Kind      string `json:"kind"`
		Disclosed bool   `json:"disclosed"`
	} `json:"transformations"`
	Baseline int64 `json:"baseline_sequence"`
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (r recordedEvidence) evidence() Evidence {
	evidence := Evidence{AccountedOperations: r.Accounted, Changed: r.Changed, BaselineSequence: r.Baseline}
	for _, item := range r.Expected {
		evidence.Expected = append(evidence.Expected, ExpectedObservation{item.Address, item.FieldPath, item.Concern, item.Value})
	}
	for _, item := range r.Observations {
		evidence.Observations = append(evidence.Observations, Observation{
			Address: item.Address, FieldPath: item.FieldPath, Concern: item.Concern, Source: item.Source, Value: item.Value,
			OperationID: text(item.OperationID), ProbeDigest: text(item.ProbeDigest), EnvelopeDigest: text(item.EnvelopeDigest),
			ConfigurationDigest: text(item.ConfigurationDigest), ObserverVersion: text(item.ObserverVersion), Origin: item.Origin,
			Sequence: item.Sequence, BindingVerified: item.BindingVerified,
		})
	}
	for _, item := range r.Transformations {
		evidence.Transformations = append(evidence.Transformations, Transformation{item.Address, item.Concern, item.Kind, item.Disclosed})
	}
	return evidence
}

// The reference recorded each check; see testdata/reference_realization.py.
type realizationVector struct {
	Function  string            `json:"function"`
	Evidence  recordedEvidence  `json:"evidence"`
	Plan      json.RawMessage   `json:"plan"`
	Strengths map[string]string `json:"strengths"`
	Request   struct {
		ProbeDigest         string `json:"probe_digest"`
		EnvelopeDigest      string `json:"envelope_digest"`
		ConfigurationDigest string `json:"configuration_digest"`
		ObserverVersion     string `json:"observer_version"`
	} `json:"request"`
	Envelope    json.RawMessage `json:"envelope"`
	Diagnostics [][2]string     `json:"diagnostics"`
}

func TestRealizationChecksMatchRecordedVectors(t *testing.T) {
	raw := gunzipFile(t, os.DirFS("testdata"), "realization-vectors.json.gz")
	var vectors []realizationVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for index, v := range vectors {
		t.Run(v.Function+"/"+strconv.Itoa(index), func(t *testing.T) {
			if v.Function == "required_strengths" {
				v.checkStrengths(t)
				return
			}
			pairs := [][2]string{}
			for _, item := range v.check(t) {
				pairs = append(pairs, [2]string{item.Code, item.Address})
			}
			want := v.Diagnostics
			if want == nil {
				want = [][2]string{}
			}
			if diff := cmp.Diff(want, pairs); diff != "" {
				t.Errorf("%s mismatch (-want +got):\n%s", v.Function, diff)
			}
		})
	}
}

// checkStrengths compares the required strengths of the recorded envelope.
func (v realizationVector) checkStrengths(t *testing.T) {
	t.Helper()
	var envelope binding.RealizationEnvelopeV1
	if err := json.Unmarshal(v.Envelope, &envelope); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(v.Strengths, RequiredStrengths(envelope)); diff != "" {
		t.Errorf("RequiredStrengths() mismatch (-want +got):\n%s", diff)
	}
}

// check runs the recorded reference function on the vector inputs.
func (v realizationVector) check(t *testing.T) []diagnostic.Diagnostic {
	t.Helper()
	evidence := v.Evidence.evidence()
	switch v.Function {
	case "operation_inventory_diagnostics":
		var plan binding.ProvisioningPlanV1
		if err := json.Unmarshal(v.Plan, &plan); err != nil {
			t.Fatal(err)
		}
		return OperationInventoryDiagnostics(plan, evidence, v.Strengths)
	case "observation_diagnostics":
		request := Request{ProbeDigest: v.Request.ProbeDigest, EnvelopeDigest: v.Request.EnvelopeDigest, ConfigurationDigest: v.Request.ConfigurationDigest, ObserverVersion: v.Request.ObserverVersion}
		return ObservationDiagnostics(request, evidence, v.Strengths)
	default:
		return TransformationDiagnostics(evidence)
	}
}
