package processor

import (
	"encoding/json"
	"strconv"
	"strings"
)

// ParticipantInvocationTools compiles the tool relation of one behavior
// specification without an autonomous policy. The implementation selection
// and limits bound the relation; they grant no cadence, scheduler state or
// effect authority. The result holds the invocation tool bindings and the
// shared-time bindings of their actions, in the compiled model's JSON form.
func ParticipantInvocationTools(model RuntimeModel, specificationAddress, implementationRef string, maxActions *int64, maxInFlight int64) (bindings, temporal json.RawMessage, err error) {
	owned, err := nativeRuntimeModel(model)
	if err != nil {
		return nil, nil, err
	}
	specification, known := owned.participants.specifications[specificationAddress]
	if !known || owned.view.Descriptive || implementationRef == "" || maxInFlight < 1 || maxActions != nil && *maxActions < maxInFlight {
		return nil, nil, invalidCompiled()
	}
	state, err := newCompilerState(owned.view.Original, false)
	if err != nil {
		return nil, nil, err
	}
	state.actions, state.boundaries, state.tools = owned.participants.actions, owned.participants.boundaries, owned.participants.tools
	attempts := int64(1)
	if maxActions != nil {
		attempts = *maxActions
	}
	source := participantExecutionSource{ParticipantImplementationRef: implementationRef,
		MaxActionAttempts: json.Number(strconv.FormatInt(attempts, 10)), MaxInFlight: json.Number(strconv.FormatInt(maxInFlight, 10))}
	tools := state.participantInvocationTools(invocationToolScope{specificationAddress, specification.ParticipantAddresses, source})
	actions := []string{}
	for _, tool := range tools {
		actions = append(actions, strings.TrimPrefix(tool.ActionContractAddress, termParticipant+"."+termActionContract+"."))
	}
	shared := state.participantTemporalBindings(actions)
	if state.err != nil {
		return nil, nil, state.err
	}
	if bindings, err = json.Marshal(tools); err != nil {
		return nil, nil, err
	}
	temporal, err = json.Marshal(shared)
	return bindings, temporal, err
}
