package provider

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

// These heads come from the Python reference inject_order_head for the same requests.
const (
	firstOrderHead = "sha256:9ac1fa7c338368862919fbc8e269989bff1fe357d2fe398830a596fc88573830"
	scheduleHead   = "sha256:e2b1a4097f670c6ba1c213d94e2585c8dceeaf6c19c7e15d051efdea20953ee0"
)

type orderClaim struct {
	id, head, predecessor string
	position              int
	edit                  func(request map[string]any)
}

func orderedInjectRecord(t *testing.T, claim orderClaim) operationRecord {
	t.Helper()
	body, err := os.ReadFile("../../../../contracts/fixtures/control-plane/inject-occurrence-v1/valid/participant-free-environment.json")
	if err != nil {
		t.Fatal(err)
	}
	var occurrence map[string]any
	if err = json.Unmarshal(body, &occurrence); err != nil {
		t.Fatal(err)
	}
	request, _ := occurrence["request"].(map[string]any)
	delete(request, "input_ref")
	request["request_key"], request["occurrence_id"], request["expected_head"] = "order-key-"+claim.id, "order-occurrence-"+claim.id, claim.head
	if claim.edit != nil {
		claim.edit(request)
	}
	occurrence["operation_id"], occurrence["store_revision"] = "order-operation-"+claim.id, "7"
	occurrence["order"] = map[string]any{"scope": request["run_scope"], "predecessor": claim.predecessor, "position": claim.position}
	var record operationRecord
	record.data.Inject = new(binding.InjectOccurrenceV1)
	if err = remarshal(occurrence, record.data.Inject); err != nil {
		t.Fatal(err)
	}
	if err = remarshal(map[string]any{"operation_id": "order-operation-" + claim.id}, &record.data.Receipt); err != nil {
		t.Fatal(err)
	}
	if err = remarshal(map[string]any{"state": "running"}, &record.data.Status); err != nil {
		t.Fatal(err)
	}
	return record
}

func remarshal(source, target any) error {
	body, err := json.Marshal(source)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, target)
}

func TestNewInjectClaimFollowsTheAdmittedOrderChain(t *testing.T) {
	first := orderClaim{id: "1", head: injectOrderGenesis, predecessor: injectOrderGenesis, position: 1}
	second := orderClaim{id: "2", head: firstOrderHead, predecessor: firstOrderHead, position: 2}
	forged := orderClaim{id: "2", head: "order-head-forged", predecessor: "order-head-forged", position: 2}
	for _, row := range []struct {
		name      string
		retained  []orderClaim
		candidate orderClaim
		admitted  bool
	}{
		{"genesis claim", nil, first, true},
		{"first claim skips a position", nil, orderClaim{id: "1", head: injectOrderGenesis, predecessor: injectOrderGenesis, position: 2}, false},
		{"first claim names another head", nil, orderClaim{id: "1", head: "order-head-9", predecessor: "order-head-9", position: 1}, false},
		{"next claim binds the preceding head", []orderClaim{first}, second, true},
		{"next claim forges the preceding head", []orderClaim{first}, forged, false},
		{"next claim reuses a position", []orderClaim{first}, orderClaim{id: "2", head: firstOrderHead, predecessor: firstOrderHead, position: 1}, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			records := make([]OperationRecord, 0, len(row.retained))
			for _, claim := range row.retained {
				records = append(records, orderedInjectRecord(t, claim))
			}
			err := ValidateNewClaim(orderedInjectRecord(t, row.candidate), ClaimState{Snapshot: SnapshotState{Revision: 7}, Records: records}, ClaimOptions{})
			if row.admitted && err != nil || !row.admitted && !errors.Is(err, ErrConflict) {
				t.Fatalf("claim admission returned %v, want admitted %t", err, row.admitted)
			}
		})
	}
}

func TestInjectOrderHeadUsesTheDefaultedRequest(t *testing.T) {
	record := orderedInjectRecord(t, orderClaim{id: "1", head: injectOrderGenesis, predecessor: injectOrderGenesis, position: 1})
	if head, err := injectOrderHead(record.data.Inject); err != nil || head != firstOrderHead {
		t.Fatalf("order head = %q, %v; want %q", head, err, firstOrderHead)
	}
	scheduled := orderClaim{id: "2", head: "order-head-9", predecessor: "order-head-9", position: 2, edit: func(request map[string]any) {
		request["request_key"], request["occurrence_id"] = "researcher-release-key-1", "release-occurrence-1"
		request["placement"] = map[string]any{"kind": "schedule", "event": "orchestration.event.gate",
			"script": "orchestration.script.notice", "slot": "notice-slot"}
	}}
	record = orderedInjectRecord(t, scheduled)
	if head, err := injectOrderHead(record.data.Inject); err != nil || head != scheduleHead {
		t.Fatalf("schedule order head = %q, %v; want %q", head, err, scheduleHead)
	}
}

// Stored claims that do not replay as one admitted history are an integrity
// failure of the store, not a conflict with the new request.
func TestStoredInjectHistoryFailureIsAnIntegrityFault(t *testing.T) {
	first := orderClaim{id: "1", head: injectOrderGenesis, predecessor: injectOrderGenesis, position: 1}
	forged := orderClaim{id: "2", head: "order-head-forged", predecessor: "order-head-forged", position: 2}
	reused := orderClaim{id: "2", head: firstOrderHead, predecessor: firstOrderHead, position: 2, edit: func(request map[string]any) {
		request["occurrence_id"] = "order-occurrence-1"
	}}
	candidate := orderClaim{id: "3", head: "order-head-3", predecessor: "order-head-3", position: 3}
	for name, retained := range map[string][]orderClaim{"broken chain": {first, forged}, "reused occurrence": {first, reused}} {
		t.Run(name, func(t *testing.T) {
			records := make([]OperationRecord, 0, len(retained))
			for _, claim := range retained {
				records = append(records, orderedInjectRecord(t, claim))
			}
			err := ValidateNewClaim(orderedInjectRecord(t, candidate), ClaimState{Snapshot: SnapshotState{Revision: 7}, Records: records}, ClaimOptions{})
			if category, _ := fault.CategoryOf(err); category != fault.EvidenceIntegrity {
				t.Fatalf("claim admission returned %v, want an evidence-integrity fault", err)
			}
		})
	}
}
