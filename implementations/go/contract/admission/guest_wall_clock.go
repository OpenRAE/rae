package admission

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const (
	fieldGuestWallClock          = "guest_wall_clock"
	fieldClocks                  = "clocks"
	fieldSourcePointer           = "source_pointer"
	modelProvisionerCapabilities = "ProvisionerCapabilitiesModel"
	fieldSupportsGuestWallClock  = "supports_guest_wall_clock"
	fieldProgressionPolicy       = "progression_policy"
	fieldSourceDomain            = "source_domain"
)

// guestClockIndex holds the declarations that live node operations share.
type guestClockIndex struct{ clocks, declarations map[string]any }

// guestClockMembers returns the supplied authored and resolved members.
// An explicit null is a supplied member.
func guestClockMembers(payload any) (authored, resolved any, present bool) {
	authored, hasAuthored := object(at(payload, "spec", termNode))[fieldGuestWallClock]
	resolved, hasResolved := object(payload)[fieldGuestWallClock]
	return authored, resolved, hasAuthored || hasResolved
}

// guestClockOperations requires consistent, authored clock requests on live node
// operations. A deletion keeps its historical payload.
func (e *Validator) guestClockOperations(operations []any) error {
	index := guestClockIndex{clocks: map[string]any{}, declarations: map[string]any{}}
	for _, operation := range operations {
		if stringAt(operation, "action") == "delete" {
			continue
		}
		authored, resolved, present := guestClockMembers(at(operation, "payload"))
		if !present {
			continue
		}
		if stringAt(operation, "resource_type") != termNode {
			return invalid()
		}
		request, err := e.guestClockRequest(resolved)
		if err != nil {
			return err
		}
		if err := guestClockAuthoredRefs(authored, request); err != nil {
			return err
		}
		if err := index.add(request); err != nil {
			return err
		}
	}
	return nil
}

// guestClockRequest admits one request and returns its complete projection.
func (e *Validator) guestClockRequest(resolved any) (map[string]any, error) {
	raw, err := json.Marshal(resolved)
	if err != nil {
		return nil, invalid()
	}
	// The admission of the enclosing plan bounds the size of this copy.
	request, err := e.low.DefaultedObjectFragment("provisioning-plan-v1", "#/$defs/GuestWallClockRequestModel", raw, ingress.Limits{MaxBytes: math.MaxInt, MaxDepth: 64})
	if err != nil {
		return nil, err
	}
	clock, domain := at(request, "clock"), at(request, "domain")
	if stringAt(domain, "epoch") != epochUnix || stringAt(clock, "time_domain_address") != stringAt(domain, "address") || stringAt(clock, "authority_kind") == termRuntime {
		return nil, invalid()
	}
	if err := guestClockMapping(request); err != nil {
		return nil, err
	}
	if err := timeDeclaration(guestClockDeclaration(request)); err != nil {
		return nil, err
	}
	// The digest owner refuses an integer outside the portable JSON range.
	if _, err := jsonDigest(request); err != nil {
		return nil, invalid()
	}
	return request, nil
}

func guestClockMapping(request any) error {
	mapping, source := at(request, "mapping"), at(request, fieldSourceDomain)
	if mapping == nil && source == nil {
		return nil
	}
	return require(mapping != nil && source != nil &&
		stringAt(request, "clock", "authority_kind") == kindBackend &&
		stringAt(source, termKind) == termWallClock && stringAt(source, "epoch") == epochUnix &&
		stringAt(mapping, "source_domain_address") == stringAt(source, "address") &&
		stringAt(mapping, "target_domain_address") == stringAt(request, "domain", "address"))
}

// guestClockDeclaration projects one request into the shared time declaration.
func guestClockDeclaration(request any) map[string]any {
	keyedByAddress := func(records ...any) map[string]any {
		result := map[string]any{}
		for _, record := range records {
			if record != nil {
				result[stringAt(record, "address")] = record
			}
		}
		return result
	}
	return map[string]any{
		termDomains:              keyedByAddress(at(request, "domain"), at(request, fieldSourceDomain)),
		fieldClocks:              keyedByAddress(at(request, "clock")),
		fieldMappings:            keyedByAddress(at(request, "mapping")),
		fieldProgressionPolicies: keyedByAddress(at(request, fieldProgressionPolicy)),
	}
}

func guestClockAuthoredRefs(authored any, request map[string]any) error {
	reference, ok := at(authored, "clock_ref").(string)
	if !ok || !guestClockAddress("clock", reference, stringAt(request, "clock", "address")) {
		return invalid()
	}
	mapping := at(authored, "mapping_ref")
	if mapping == nil {
		return require(at(request, "mapping") == nil)
	}
	reference, ok = mapping.(string)
	return require(ok && guestClockAddress("mapping", reference, stringAt(request, "mapping", "address")))
}

func guestClockAddress(kind, reference, expected string) bool {
	rendered, err := address.Render(termTime, kind, reference)
	return err == nil && rendered == expected
}

func (index guestClockIndex) add(request map[string]any) error {
	clock := stringAt(request, "clock", "address")
	if prior, exists := index.clocks[clock]; exists && !equal(prior, request) {
		return invalid()
	}
	index.clocks[clock] = request
	for _, member := range []struct{ field, prefix string }{
		{"clock", "time.clock."},
		{fieldDomain, "time.domain."},
		{"mapping", "time.mapping."},
		{fieldSourceDomain, "time.domain."},
		{fieldProgressionPolicy, "time.policy."},
	} {
		declaration := request[member.field]
		if declaration == nil {
			continue
		}
		key := stringAt(declaration, "address")
		if prior, exists := index.declarations[key]; !strings.HasPrefix(key, member.prefix) || exists && !equal(prior, declaration) {
			return invalid()
		}
		index.declarations[key] = declaration
	}
	return nil
}

// guestClockGranted reports whether a provider change grants a clock binding to
// a node. Only an author can select a guest wall clock.
func guestClockGranted(origins []any) bool {
	for _, origin := range origins {
		for _, field := range []string{termFieldPointer, fieldSourcePointer} {
			tokens := strings.Split(strings.TrimPrefix(stringAt(origin, field), "/"), "/")
			if len(tokens) > 2 && tokens[0] == termNodes && tokens[2] == fieldGuestWallClock {
				return true
			}
		}
	}
	return false
}

// omitUnsupportedGuestClock gives an absent grant and a false grant the same
// published form.
func omitUnsupportedGuestClock(provisioner map[string]any) {
	if !boolean(provisioner[fieldSupportsGuestWallClock]) {
		delete(provisioner, fieldSupportsGuestWallClock)
	}
}
