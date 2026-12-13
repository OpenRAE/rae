package control

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const scheduleEpoch = "scenario_start"

// scheduledResource holds the compiled facts of one event, script or story.
type scheduledResource struct {
	Name       string       `json:"name"`
	Spec       scheduleSpec `json:"spec"`
	Assertions []string     `json:"assertion_addresses"`
	Injects    []string     `json:"inject_addresses"`
	Events     []string     `json:"event_addresses"`
	Scripts    []string     `json:"script_addresses"`
}

// scheduleSpec holds the authored timing of a script or story in seconds.
type scheduleSpec struct {
	Speed  json.RawMessage            `json:"speed"`
	Start  json.RawMessage            `json:"start_time"`
	End    json.RawMessage            `json:"end_time"`
	Events map[string]json.RawMessage `json:"events"`
}

type scheduleReading struct {
	State      string `json:"state"`
	Coordinate struct {
		Segment   int64 `json:"segment"`
		Tick      int64 `json:"tick"`
		Microstep int64 `json:"microstep"`
	} `json:"coordinate"`
}

// requireAdmittedSchedule checks the retained schedule of an occurrence against the live snapshot.
func (p *runtimeOwner) requireAdmittedSchedule(occurrence binding.InjectOccurrenceV1, snapshot binding.RuntimeSnapshotV1) error {
	source, _ := occurrence.Request.Value()
	var request binding.InjectTriggerRequestV1
	if err := encodeTo(source, &request); err != nil {
		return provider.ErrConflict
	}
	reference, _ := request.Plan.Value()
	pin, _ := reference.Digest.Value()
	registered, found := p.injectPlans.Load(pin)
	plan, ok := registered.(planning.ExecutionPlan)
	if !found || !ok {
		return provider.ErrConflict
	}
	return p.requireInjectSchedule(plan.Model(), request, snapshot)
}

// requireInjectSchedule refuses a scheduled inject unless the one shared clock is at its authored event cut.
// An inject with another placement kind has no schedule to check.
func (p *runtimeOwner) requireInjectSchedule(model processor.RuntimeModel, request binding.InjectTriggerRequestV1, snapshot binding.RuntimeSnapshotV1) error {
	raw, _ := request.Placement.Value()
	placement, err := decodeInjectSchedule(raw)
	if err != nil {
		return provider.ErrConflict
	}
	if placement.Kind != injectScheduleKind {
		return nil
	}
	inject, _ := request.Inject.Value()
	view := model.View()
	event, script, story, err := scheduleMembership(view, inject, placement)
	if err != nil {
		return err
	}
	if len(event.Assertions) > 0 || len(view.TimeModel.Clocks) != 1 {
		return provider.ErrConflict
	}
	seconds, err := p.scheduleSeconds(model, snapshot)
	if err != nil {
		return err
	}
	if !unitSpeed(script.Spec) || story != nil && !unitSpeed(story.Spec) {
		return provider.ErrConflict
	}
	return requireEventCut(script.Spec, event.Name, seconds)
}

// scheduleMembership resolves the placement to compiled resources. The story is optional.
func scheduleMembership(view processor.CompiledScenario, inject string, placement injectSchedule) (scheduledResource, scheduledResource, *scheduledResource, error) {
	event, foundEvent := scheduledResourceAt(view, "event", placement.Event)
	script, foundScript := scheduledResourceAt(view, "script", placement.Script)
	if !foundEvent || !foundScript || !slices.Contains(event.Injects, inject) || !slices.Contains(script.Events, placement.Event) {
		return scheduledResource{}, scheduledResource{}, nil, provider.ErrConflict
	}
	if placement.Story == "" {
		return event, script, nil, nil
	}
	story, foundStory := scheduledResourceAt(view, "story", placement.Story)
	if !foundStory || !slices.Contains(story.Scripts, placement.Script) {
		return scheduledResource{}, scheduledResource{}, nil, provider.ErrConflict
	}
	return event, script, &story, nil
}

func scheduledResourceAt(view processor.CompiledScenario, kind, address string) (scheduledResource, bool) {
	index := slices.IndexFunc(view.Resources, func(resource processor.Resource) bool {
		return resource.Kind == kind && resource.Address == address
	})
	if index < 0 {
		return scheduledResource{}, false
	}
	var resource scheduledResource
	return resource, json.Unmarshal(view.Resources[index].Payload.JSON(), &resource) == nil
}

// scheduleSeconds maps the running clock reading to exact seconds after the scenario start.
func (p *runtimeOwner) scheduleSeconds(model processor.RuntimeModel, snapshot binding.RuntimeSnapshotV1) (*big.Rat, error) {
	declaration, err := compiledTimeDeclaration(model)
	if err != nil || declaration == nil {
		return nil, provider.ErrConflict
	}
	state, err := p.timeState(snapshot)
	if err != nil {
		return nil, provider.ErrConflict
	}
	declared := model.View().TimeModel
	if _, valid := timeStateMatchesDeclaration(state, *declaration, declared.Clocks, declared.ProgressionPolicies); !valid {
		return nil, provider.ErrConflict
	}
	clock := declared.Clocks[0]
	clocks, _ := state.Clocks.Value()
	var reading scheduleReading
	if json.Unmarshal(clocks[clock.Address], &reading) != nil {
		return nil, provider.ErrConflict
	}
	index := slices.IndexFunc(declared.Domains, func(domain processor.TimeDomain) bool { return domain.Address == clock.TimeDomainAddress })
	if index < 0 || declared.Domains[index].Epoch != scheduleEpoch {
		return nil, provider.ErrConflict
	}
	if reading.Coordinate.Segment != 0 || reading.State != stateRunning || reading.Coordinate.Microstep != 0 {
		return nil, provider.ErrConflict
	}
	domain := declared.Domains[index]
	numerator, validNumerator := new(big.Rat).SetString(domain.TickNumerator.String())
	denominator, validDenominator := new(big.Rat).SetString(domain.TickDenominator.String())
	if !validNumerator || !validDenominator || denominator.Sign() == 0 {
		return nil, provider.ErrConflict
	}
	seconds := new(big.Rat).SetInt64(reading.Coordinate.Tick)
	return seconds.Mul(seconds, numerator).Quo(seconds, denominator), nil
}

func unitSpeed(spec scheduleSpec) bool {
	speed, valid := authoredSeconds(spec.Speed)
	return valid && speed.Cmp(big.NewRat(1, 1)) == 0
}

// requireEventCut refuses a clock time outside the script window or away from the authored event time.
func requireEventCut(spec scheduleSpec, event string, seconds *big.Rat) error {
	scheduled, validEvent := authoredSeconds(spec.Events[event])
	start, validStart := authoredSeconds(spec.Start)
	end, validEnd := authoredSeconds(spec.End)
	if !validEvent || !validStart || !validEnd {
		return provider.ErrConflict
	}
	if start.Cmp(seconds) > 0 || seconds.Cmp(end) > 0 || seconds.Cmp(scheduled) != 0 {
		return provider.ErrConflict
	}
	return nil
}

// authoredSeconds reads a JSON number as an exact value.
// An integer keeps its exact value. A fraction takes the value of its shortest float64 text.
func authoredSeconds(raw json.RawMessage) (*big.Rat, bool) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return nil, false
	}
	number, isNumber := value.(json.Number)
	if !isNumber {
		return nil, false
	}
	text := number.String()
	if _, err := number.Int64(); err != nil {
		if _, exact := new(big.Int).SetString(text, 10); !exact {
			fraction, parseErr := strconv.ParseFloat(text, 64)
			if parseErr != nil || math.IsInf(fraction, 0) || math.IsNaN(fraction) {
				return nil, false
			}
			text = strconv.FormatFloat(fraction, 'g', -1, 64)
		}
	}
	return new(big.Rat).SetString(text)
}
