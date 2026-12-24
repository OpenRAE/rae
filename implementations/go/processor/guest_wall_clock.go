package processor

import (
	"bytes"
	"encoding/json"
)

// guestWallClockWire is the resolved boot request of one bound node.
type guestWallClockWire struct {
	Clock             any `json:"clock"`
	Domain            any `json:"domain"`
	ProgressionPolicy any `json:"progression_policy,omitempty"`
	Mapping           any `json:"mapping,omitempty"`
	SourceDomain      any `json:"source_domain,omitempty"`
}

// guestTimeDeclarations is the wire projection that every bound node reads.
type guestTimeDeclarations struct {
	Domains  map[string]map[string]any `json:"domains"`
	Clocks   map[string]map[string]any `json:"clocks"`
	Mappings map[string]map[string]any `json:"mappings"`
	Policies map[string]map[string]any `json:"progression_policies"`

	policyByClock map[string]map[string]any
}

// guestWallClockRequest projects the declarations that a node binding selects.
// It returns nil when the node has no binding.
func (state *compilerState) guestWallClockRequest(raw json.RawMessage) *guestWallClockWire {
	if state.err != nil || len(raw) == 0 || bytes.Equal(raw, []byte(termNull)) {
		return nil
	}
	var reference struct {
		Clock   string `json:"clock_ref"`
		Mapping string `json:"mapping_ref"`
	}
	declarations := state.guestTimeDeclarations()
	if declarations == nil || json.Unmarshal(raw, &reference) != nil {
		state.err = invalidCompiled()
		return nil
	}
	address := state.address("time", "clock", reference.Clock)
	clock := declarations.Clocks[address]
	domain := declarations.domain(clock, "time_domain_address")
	if clock == nil || domain == nil {
		state.err = invalidCompiled()
		return nil
	}
	request := &guestWallClockWire{Clock: clock, Domain: domain}
	if policy, present := declarations.policyByClock[address]; present {
		request.ProgressionPolicy = policy
	}
	if reference.Mapping == "" {
		return request
	}
	mapping := declarations.Mappings[state.address("time", "mapping", reference.Mapping)]
	source := declarations.domain(mapping, "source_domain_address")
	if mapping == nil || source == nil {
		state.err = invalidCompiled()
		return nil
	}
	request.Mapping, request.SourceDomain = mapping, source
	return request
}

func (d *guestTimeDeclarations) domain(owner map[string]any, field string) map[string]any {
	address, _ := owner[field].(string)
	return d.Domains[address]
}

// guestTimeDeclarations projects the compiled time model once for all nodes.
func (state *compilerState) guestTimeDeclarations() *guestTimeDeclarations {
	if state.guestTime != nil {
		return state.guestTime
	}
	contract, err := timeModelContract(state.model.TimeModel)
	if err != nil {
		return nil
	}
	raw, err := json.Marshal(contract)
	if err != nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var result guestTimeDeclarations
	if decoder.Decode(&result) != nil {
		return nil
	}
	result.policyByClock = make(map[string]map[string]any, len(result.Policies))
	for _, policy := range result.Policies {
		if clock, bound := policy["clock_address"].(string); bound {
			result.policyByClock[clock] = policy
		}
		for field, value := range policy {
			if value == nil {
				delete(policy, field)
			}
		}
	}
	state.guestTime = &result
	return state.guestTime
}
