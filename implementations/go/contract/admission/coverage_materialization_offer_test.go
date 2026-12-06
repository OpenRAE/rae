package admission

import (
	"fmt"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/base/value"
)

func TestRealizationOpenOfferDiagnosticsKeepClosedScope(t *testing.T) {
	owner := boundTestOwner(t)
	envelope := preparedEnvelopeFixture(t, "closed")
	for _, test := range []struct {
		path string
		code string
	}{
		{"nodes.host.runtime.database_services[0].engine", "realization-envelope.subsumption.requested-unconstrained"},
		{"nodes.host.runtime.database_services[0].foreign", "realization-envelope.subsumption.closure-mismatch"},
		{"nodes.host.runtime.environment", ""},
	} {
		t.Run(test.path, func(t *testing.T) {
			findings, err := RealizationOpenOfferDiagnostics(owner, envelope, []string{test.path, test.path})
			requireNoError(t, err)
			checkRealizationMemberFinding(t, findings, test.code)
		})
	}
}

func TestRealizationOfferDiagnosticsPreserveInvalidInheritedWidening(t *testing.T) {
	owner := boundTestOwner(t)
	var reference struct {
		Envelope    binding.RealizationEnvelopeV1 `json:"envelope"`
		Diagnostics []diagnostic.Diagnostic       `json:"diagnostics"`
	}
	readFullReferenceJSON(t, "testdata/backend/widen-reference.json", &reference)
	if len(reference.Diagnostics) == 0 {
		t.Fatal("reference has no inherited widening")
	}
	member := offerTestValue(t, owner, map[string]any{})
	for _, test := range []struct {
		name  string
		check func() ([]diagnostic.Diagnostic, error)
	}{
		{"open scope", func() ([]diagnostic.Diagnostic, error) {
			return RealizationOpenOfferDiagnostics(owner, reference.Envelope, []string{"nodes.host"})
		}},
		{"member", func() ([]diagnostic.Diagnostic, error) {
			return RealizationMemberDiagnostics(owner, reference.Envelope, member, nil)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			findings, err := test.check()
			requireNoError(t, err)
			if len(findings) != 1 {
				t.Fatalf("expected one diagnostic for the supplied envelope: %+v", findings)
			}
			want, actual := reference.Diagnostics[0], findings[0]
			if actual.Code != want.Code || actual.Address != want.Address || actual.Message != want.Message {
				t.Fatalf("diagnostic mismatch: got %+v, want %+v", actual, want)
			}
		})
	}
}

func TestRealizationOfferDiagnosticsRejectUnboundedAndUnverifiedInputs(t *testing.T) {
	owner := boundTestOwner(t)
	envelope := preparedEnvelopeFixture(t, "closed")
	actual := offerTestValue(t, owner, map[string]any{})
	var unverified binding.RealizationEnvelopeV1
	paths := make([]string, value.Runtime().MaxMembers+1)
	for index := range paths {
		paths[index] = fmt.Sprintf("nodes.node%d", index)
	}
	for _, test := range []struct {
		name  string
		check func() ([]diagnostic.Diagnostic, error)
	}{
		{"malformed path", func() ([]diagnostic.Diagnostic, error) {
			return RealizationOpenOfferDiagnostics(owner, envelope, []string{"nodes..host"})
		}},
		{"oversized path list", func() ([]diagnostic.Diagnostic, error) {
			return RealizationOpenOfferDiagnostics(owner, envelope, paths)
		}},
		{"missing open offer authority", func() ([]diagnostic.Diagnostic, error) {
			return RealizationOpenOfferDiagnostics(nil, envelope, []string{"nodes.host"})
		}},
		{"invalid member envelope", func() ([]diagnostic.Diagnostic, error) {
			return RealizationMemberDiagnostics(owner, unverified, actual, nil)
		}},
		{"foreign member projection", func() ([]diagnostic.Diagnostic, error) {
			return RealizationMemberDiagnostics(owner, envelope, foreignOfferValue{actual}, nil)
		}},
		{"oversize member presence", func() ([]diagnostic.Diagnostic, error) {
			return RealizationMemberDiagnostics(owner, envelope, actual, map[string][]string{"nodes": paths})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if findings, err := test.check(); err == nil || findings != nil {
				t.Fatalf("unverified diagnostic findings=%+v err=%v", findings, err)
			}
		})
	}
}
