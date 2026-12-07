package admission

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func TestParticipantInjectLocalRules(t *testing.T) {
	e := boundTestOwner(t)
	for id, file := range map[string]string{
		"participant-inject-application-local-consistency":      "participant-inject-application-v1",
		"participant-inject-delivery-local-consistency":         "participant-inject-delivery-v1",
		"participant-inject-delivery-receipt-local-consistency": "participant-inject-delivery-receipt-v1",
	} {
		root := fixtureObject(t, "fixtures/control-plane/"+file+"/valid/basic.json")
		rule, ok := e.checker(id)
		if !ok {
			t.Fatalf("missing rule %s", id)
		}
		if err := rule.check(validation.Invocation{Instance: root}); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, test := range []struct {
		name, encoding, content string
		valid                   bool
	}{
		{"exact UTF-8 bound", "utf-8", strings.Repeat("a", 65536), true},
		{"UTF-8 byte overflow", "utf-8", strings.Repeat("é", 32769), false},
		{"exact base64 bound", "base64", base64.StdEncoding.EncodeToString(make([]byte, 65536)), true},
		{"base64 byte overflow", "base64", base64.StdEncoding.EncodeToString(make([]byte, 65537)), false},
		{"base64 line break", "base64", "YWJj\n", false},
		{"reference trailing bits", "base64", "YR==", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := fixtureObject(t, "fixtures/control-plane/participant-inject-delivery-v1/valid/basic.json")
			root["content_encoding"], root["content"] = test.encoding, test.content
			if err := participantInjectContent(root); (err == nil) != test.valid {
				t.Errorf("content boundary = %v, want valid=%v", err, test.valid)
			}
		})
	}
	root := fixtureObject(t, "fixtures/control-plane/participant-inject-delivery-v1/valid/basic.json")
	root["source_snapshot_ref"] = "runtime.snapshot.revision.999"
	if err := participantInjectContent(root); err == nil {
		t.Error("snapshot cut mismatch was accepted")
	}
}

func TestControlledDeliveryRequiresTheSameAcceptedApplication(t *testing.T) {
	const evaluation = "participant-control-evaluation-v1"
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	root := fixtureObject(t, "fixtures/participant-runtime/"+evaluation+"/valid/teaching-inject.json")
	cut := at(root, "request", "context")
	resolve := controlResolution{owner: owner, id: evaluation}
	coordinates := controlledDeliveryCoordinates(t, root)
	target, err := resolve.fragment("ControlInjectEffectModel", coordinates)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name, path, field, replacement string
		accepted                       bool
	}{
		{name: "exact admitted application", accepted: true},
		{name: "ordinary delivery cannot supply control proof", path: "application", field: "control"},
		{name: "foreign delivery address", path: "application", field: "delivery_address", replacement: "delivery.other"},
		{name: "foreign disclosed item", path: "disclosed_item", field: "artifact_id", replacement: "other-item"},
		{name: "foreign visibility projection", field: "visibility_projection_ref", replacement: "other-disclosure"},
	} {
		t.Run(row.name, func(t *testing.T) {
			body := controlledDeliveryFixture(t, target)
			join := body
			if row.path != "" {
				join = object(at(body, row.path))
			}
			if row.field == "control" {
				join[row.field] = nil
			} else if row.field != "" {
				join[row.field] = row.replacement
			}
			const contract = "participant-inject-delivery-v1"
			application, err := structural.Validate(contract, controlJSON(t, body), experimentProjectionLimits(), nil)
			if err != nil {
				t.Fatal(err)
			}
			delivery := stringAt(target, "delivery_ref", "ref")
			resolve.snapshot.InjectOwners = map[string]ControlInjectOwner{delivery: {
				Digest: stringAt(target, "delivery_ref", "digest"), Controlled: true,
				Coordinates: coordinates, Application: application,
			}}
			if err := resolve.inject(target, cut); (err == nil) != row.accepted {
				t.Fatalf("delivery admitted=%t, want %t: %v", err == nil, row.accepted, err)
			}
		})
	}
}

func controlledDeliveryCoordinates(t *testing.T, root map[string]any) []byte {
	t.Helper()
	for _, result := range array(root["results"]) {
		if stringAt(result, "payload", "kind") == "effect-request" {
			return controlJSON(t, at(result, "payload", "target"))
		}
	}
	t.Fatal("teaching fixture has no effect request")
	return nil
}

func controlledDeliveryFixture(t *testing.T, target any) map[string]any {
	t.Helper()
	body := fixtureObject(t, "fixtures/control-plane/participant-inject-delivery-v1/valid/basic.json")
	body["participant_address"], body["episode_id"] = at(target, "participant_address"), at(target, "episode_id")
	application := object(body["application"])
	application["participant_address"], application["episode_id"] = body["participant_address"], body["episode_id"]
	application["delivery_address"], application["delivery_digest"] = at(target, "delivery_ref", "ref"), at(target, "delivery_ref", "digest")
	application["control"] = map[string]any{"event_id": "accepted-control", "digest": at(target, "delivery_ref", "digest"),
		"occurrence_revision": 1}
	object(body["disclosed_item"])["artifact_id"] = at(target, "result_item_ref")
	body["visibility_projection_ref"] = at(target, "disclosure_ref", "ref")
	return body
}
