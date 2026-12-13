package control

import "testing"

// Python: participant_driver_failure.commit_driver_failure records the
// failure while effect admission is already stopped.
func TestSchedulingDriverRecordsFailureAfterAdmissionStopped(t *testing.T) {
	rig := newDriverRig(t, "real_time", exhaustedAfterFirstAction(t))
	before := rig.store.snapshot
	rig.start(t)
	wait := rig.pacer.next(t, rig.done)
	rig.owner.authority = revokingAuthority{}
	rig.store.stopped = true
	rig.pacer.elapse(wait, wait.delay)
	if err := <-rig.done; err == nil {
		t.Fatal("driver failure was not reported")
	}
	if len(rig.store.records) != 1 || rig.store.snapshot.Revision != before.Revision+1 {
		t.Fatalf("records=%d revision=%d", len(rig.store.records), rig.store.snapshot.Revision)
	}
	for _, record := range rig.store.records {
		if state, _ := record.Status().State.Value(); state != stateFailed {
			t.Fatalf("failure record state=%s", state)
		}
	}
}
