package admission

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type materializationRetainedFixture struct {
	SDL    string                      `json:"SDL"`
	Phase  materializationPhaseFixture `json:"Phase"`
	Record json.RawMessage             `json:"Record"`
}
type materializationInventoryFixture struct {
	materializationExecutionFixture

	Envelope json.RawMessage                  `json:"Envelope"`
	Retained []materializationRetainedFixture `json:"Retained"`
}
type materializationInventoryTestContext struct {
	*materializationExecutionTestContext

	envelope validation.Value
	retained []materializationRetainedFixture
}

func (c *materializationInventoryTestContext) MaterializationEnvelope() validation.Value {
	return c.envelope
}
func (c *materializationInventoryTestContext) CompileMaterialization(request MaterializationCompileRequest) (MaterializationCompilation, error) {
	for _, item := range c.retained {
		if digest.SHA256(request.Source) == item.Phase.SourceSHA256 {
			return item.Phase.compilation(), nil
		}
	}
	return c.materializationExecutionTestContext.CompileMaterialization(request)
}
func (c *materializationInventoryTestContext) RetainedMaterializationSDL(record json.RawMessage) ([]byte, error) {
	v, err := materializationJSON(record)
	if err != nil {
		return nil, err
	}
	for _, item := range c.retained {
		candidate, parseErr := materializationJSON(item.Record)
		if parseErr != nil {
			return nil, parseErr
		}
		if equal(candidate, v) {
			return []byte(item.SDL), nil
		}
	}
	return nil, errors.New("private-protected-archive-refusal")
}
func materializationInventoryTestFixture(t *testing.T, e *Validator, g materializationInventoryFixture) *materializationInventoryTestContext {
	t.Helper()
	envelope, err := e.Validate("realization-envelope-v1", g.Envelope, ingress.Limits{MaxBytes: 8 * 1048576, MaxDepth: 64}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &materializationInventoryTestContext{materializationExecutionTestContext: materializationExecutionTestFixture(t, e, g.materializationExecutionFixture), envelope: envelope, retained: g.Retained}
}
func TestMaterializationInventoryBindsLineageAndLifecycleToProtectedPredecessor(t *testing.T) {
	e := boundTestOwner(t)
	raw, err := os.ReadFile("testdata/materialization-inventory.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []materializationInventoryFixture
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, g := range cases {
		t.Run(g.Name, func(t *testing.T) {
			c := materializationInventoryTestFixture(t, e, g)
			materializationInventoryTestPhases(t, e, c)
			document, err := materializationJSON(g.Current.FullDocument)
			if err != nil {
				t.Fatal(err)
			}
			report := at(document, "materialization_provenance", "inventory")
			if _, err = e.Validate("backend-runtime-descendants-v1", controlJSON(t, report), ingress.Limits{MaxBytes: 8 * 1048576, MaxDepth: 64}, c); err != nil {
				t.Fatal(err)
			}
			checkAdmittedRuntimeDescendantInventory(t, e, c, report)
		})
	}
}

func TestMaterializationInventoryRefusesMissingOrInconsistentTrustedInputs(t *testing.T) {
	owner := boundTestOwner(t)
	var cases []materializationInventoryFixture
	readFullReferenceJSON(t, "testdata/materialization-inventory.json", &cases)
	for _, row := range []struct {
		name   string
		change func(*testing.T, *materializationInventoryTestContext)
	}{
		{"missing protected predecessor", func(_ *testing.T, c *materializationInventoryTestContext) { c.retained = nil }},
		{"unavailable compilation", func(_ *testing.T, c *materializationInventoryTestContext) {
			c.snapshot.Submission = []byte("unknown source")
		}},
		{"missing admitted plan", func(_ *testing.T, c *materializationInventoryTestContext) { c.snapshot.Plan = validation.Value{} }},
		{"missing inventory report", func(t *testing.T, c *materializationInventoryTestContext) {
			t.Helper()
			alterFixtureInventory(t, c, "remove")
		}},
		{"report belongs to another attempt", func(t *testing.T, c *materializationInventoryTestContext) {
			t.Helper()
			alterFixtureInventory(t, c, "different-attempt")
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			context := materializationInventoryTestFixture(t, owner, cases[1])
			row.change(t, context)
			snapshot, report, err := AdmitRuntimeDescendantInventory(owner, context)
			if err == nil || snapshot.Entries.Present() || report.AttemptId.Present() || strings.Contains(err.Error(), "private-protected") {
				t.Fatalf("unverified inventory yielded a projection or a private owner error: %v", err)
			}
		})
	}
}

func alterFixtureInventory(t *testing.T, c *materializationInventoryTestContext, attempt string) {
	t.Helper()
	full, err := materializationJSON(c.current.FullDocument)
	if err != nil {
		t.Fatal(err)
	}
	provenance := object(at(full, "materialization_provenance"))
	if attempt == "remove" {
		delete(provenance, "inventory")
	} else {
		object(at(provenance, "inventory"))["attempt_id"] = attempt
	}
	c.current.FullDocument = controlJSON(t, full)
}

func checkAdmittedRuntimeDescendantInventory(t *testing.T, owner *Validator, context MaterializationInventoryContext, report any) {
	t.Helper()
	snapshot, actual, err := AdmitRuntimeDescendantInventory(owner, context)
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := materializationJSON(controlJSON(t, actual))
	if err != nil || !equal(normalized, report) {
		t.Fatalf("projection did not retain the admitted report: %v", err)
	}
	entries, _ := snapshot.Entries.Value()
	for _, row := range array(at(report, "descendants")) {
		address, state := stringAt(row, "address"), stringAt(row, "state")
		entry := entries[address]
		if state == termAutoremoved {
			if entry != nil {
				t.Fatalf("removed descendant %q is still live", address)
			}
			continue
		}
		payload, err := materializationJSON(entry)
		status := termReady
		if state == termTerminated {
			status = termTerminated
		}
		if err != nil || stringAt(payload, "status") != status {
			t.Fatalf("descendant %q did not retain status %q: %v", address, status, err)
		}
	}
}

func materializationInventoryTestPhases(t *testing.T, e *Validator, c *materializationInventoryTestContext) {
	t.Helper()
	r := materializationInventory{context: c, execution: materializationExecution{owner: e, context: c, snapshot: c.snapshot}}
	if err := r.execution.load(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := r.execution.compile(c.snapshot.Submission); err != nil {
		t.Fatalf("compile: %v", err)
	}
	r.report = at(r.execution.current.full, "materialization_provenance", "inventory")
	r.originals = materializationScope(r.execution.original.resources, "provisioning")
	for _, step := range []struct {
		name  string
		check func() error
	}{
		{"report", r.boundReport}, {"binding", r.execution.binding}, {"predecessor", r.predecessor}, {"lineage", r.lineage}, {"project", r.project}, {"membership", r.membership}, {"capabilities", r.capabilities}, {"augmentation", r.augmentation},
	} {
		if err := step.check(); err != nil {
			t.Fatalf("phase %s: %v", step.name, err)
		}
	}
}
