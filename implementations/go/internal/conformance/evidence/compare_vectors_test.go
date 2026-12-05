package evidence

import (
	"encoding/json"
	"os"
	"strconv"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

var testChecker = sync.OnceValues(func() (*conformance.Checker, error) { return conformance.NewChecker("12.0.0") }) //nolint:gochecknoglobals // Immutable test owner shared across tests.

type recordedClaim struct {
	TaxonomyID                       string   `json:"taxonomy_id"`
	TaxonomyRevision                 string   `json:"taxonomy_revision"`
	RelationID                       string   `json:"relation_id"`
	Subject                          string   `json:"subject"`
	LeftCarrierRef                   *string  `json:"left_carrier_ref"`
	RightCarrierRef                  *string  `json:"right_carrier_ref"`
	ObservationProjectionRef         *string  `json:"observation_projection_ref"`
	ObservationProjectionRevision    *string  `json:"observation_projection_revision"`
	RelationParameterProfileRef      *string  `json:"relation_parameter_profile_ref"`
	RelationParameterProfileRevision *string  `json:"relation_parameter_profile_revision"`
	QuantifierScope                  string   `json:"quantifier_scope"`
	EvidenceScope                    string   `json:"evidence_scope"`
	AssuranceAxis                    *string  `json:"assurance_axis"`
	EvidenceBoundary                 string   `json:"evidence_boundary"`
	AssuranceStatus                  string   `json:"assurance_status"`
	EvidenceRefs                     []string `json:"evidence_refs"`
	Limitations                      []string `json:"limitations"`
	ExplicitNonClaims                []string `json:"explicit_non_claims"`
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (c recordedClaim) claim() conformance.Claim {
	return conformance.Claim{
		TaxonomyID: c.TaxonomyID, TaxonomyRevision: c.TaxonomyRevision, RelationID: c.RelationID, Subject: c.Subject,
		LeftCarrierRef: deref(c.LeftCarrierRef), RightCarrierRef: deref(c.RightCarrierRef),
		ObservationProjectionRef: deref(c.ObservationProjectionRef), ObservationProjectionRevision: deref(c.ObservationProjectionRevision),
		RelationParameterProfileRef: deref(c.RelationParameterProfileRef), RelationParameterProfileRevision: deref(c.RelationParameterProfileRevision),
		QuantifierScope: c.QuantifierScope, EvidenceScope: c.EvidenceScope, AssuranceAxis: deref(c.AssuranceAxis), EvidenceBoundary: c.EvidenceBoundary,
		AssuranceStatus: c.AssuranceStatus, EvidenceRefs: c.EvidenceRefs, Limitations: c.Limitations, ExplicitNonClaims: c.ExplicitNonClaims,
	}
}

type recordedBinding struct {
	ProducerID       string `json:"producer_id"`
	ProducerVersion  string `json:"producer_version"`
	ProducerDigest   string `json:"producer_digest"`
	ValidatorID      string `json:"validator_id"`
	ValidatorVersion string `json:"validator_version"`
	ValidatorDigest  string `json:"validator_digest"`
}

func (b recordedBinding) binding() Binding {
	return Binding(b)
}

type recordedIdentity struct {
	recordedBinding

	RecordID      string `json:"record_id"`
	RecordVersion string `json:"record_version"`
	RecordDigest  string `json:"record_digest"`
}

func identities(values []recordedIdentity) []RecordIdentity {
	result := []RecordIdentity{}
	for _, value := range values {
		result = append(result, RecordIdentity{value.RecordID, value.RecordVersion, value.RecordDigest, value.binding()})
	}
	return result
}

type recordedTruth struct {
	PropositionAddress string   `json:"proposition_address"`
	AssertionAddress   string   `json:"assertion_address"`
	Outcome            string   `json:"proposition_outcome"`
	EvidenceRefs       []string `json:"evidence_refs"`
}

func (t recordedTruth) truth() Truth {
	return Truth(t)
}

type recordedResult struct {
	Outcome      string      `json:"outcome"`
	CaseDigest   string      `json:"case_digest"`
	EvidenceRefs []string    `json:"evidence_refs"`
	Diagnostics  [][2]string `json:"diagnostics"`
}

type comparisonVector struct {
	Kind         string          `json:"kind"`
	Case         json.RawMessage `json:"case"`
	Evidence     json.RawMessage `json:"evidence"`
	Capabilities []string        `json:"capabilities"`
	Authentic    bool            `json:"authentic"`
	Execution    json.RawMessage `json:"execution"`
	Result       recordedResult  `json:"result"`
}

// The reference recorded each comparison from its targeted tests; see
// testdata/reference_evidence.py.
func TestComparisonsMatchRecordedVectors(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("testdata/comparison-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []comparisonVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for index, v := range vectors {
		t.Run(v.Kind+"/"+strconv.Itoa(index), func(t *testing.T) {
			var got recordedResult
			switch v.Kind {
			case "necessity":
				got = necessityVector(t, checker, v)
			case "repeatability":
				got = repeatabilityVector(t, checker, v)
			case "behavioral":
				got = behavioralVector(t, checker, v, v.Execution)
			default:
				t.Fatalf("unknown kind %q", v.Kind)
			}
			if diff := cmp.Diff(v.Result, got); diff != "" {
				t.Errorf("comparison mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func pairs(result []string, diagnostics [][2]string) recordedResult {
	return recordedResult{EvidenceRefs: result, Diagnostics: diagnostics}
}

func decodeVector(t *testing.T, raw json.RawMessage, target any) {
	t.Helper()
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}
