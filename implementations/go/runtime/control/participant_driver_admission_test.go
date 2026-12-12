package control

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// schedulingModelWith compiles the scheduling reference with one progression mode and clock authority.
//
//nolint:ireturn // The compiler returns the sealed runtime model.
func schedulingModelWith(t *testing.T, mode, authority string) processor.RuntimeModel {
	t.Helper()
	raw, err := os.ReadFile("testdata/scheduling-reference.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	if mode != "stepped" {
		source = strings.Replace(source, "advancement_mode: stepped\n", "advancement_mode: "+mode+"\n", 1)
		source = strings.Replace(source, "    step_ticks: 10\n", "", 1)
	}
	if authority != "runtime" {
		source = strings.Replace(source, "    authority_kind: runtime\n    authority_ref: runtime.time-coordinator\n",
			"    authority_kind: "+authority+"\n    authority_ref: backend.clock\n", 1)
	}
	scenario, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	return compiled.Model()
}

// Python: test_valid_backend_wall_clock_is_rejected_by_reference_runtime_admission,
// with the other cases of reference_participant_driver_diagnostics.
func TestRuntimeRefusesAnAutonomousClockWithoutADriver(t *testing.T) {
	owner, _ := emptyOwner(t)
	for _, row := range []struct {
		mode, authority string
		allowed         bool
	}{
		{"stepped", "runtime", true},
		{"real_time", "runtime", true},
		{"real_time", "backend", false},
		{"externally_paced", "runtime", false},
	} {
		t.Run(row.mode+"/"+row.authority, func(t *testing.T) {
			err := owner.requireTemporalDrivers(schedulingModelWith(t, row.mode, row.authority))
			if row.allowed && err != nil || !row.allowed && !isFaultCode(err, "runtime-participant-clock-driver-unsupported") {
				t.Fatalf("driver admission returned %v", err)
			}
		})
	}
}

func isFaultCode(err error, code string) bool {
	var failure *fault.Error
	return errors.As(err, &failure) && failure.Code() == code
}
