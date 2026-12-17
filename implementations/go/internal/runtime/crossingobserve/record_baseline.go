package main

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

func snapshotLimits() ingress.Limits { return ingress.Limits{MaxBytes: 16 << 20, MaxDepth: 32} }
func recordBaseline(ctx context.Context, s *recordingStore) (observation, error) {
	o := observation{Binding: runtimeBinding{Participant: recordParticipant, Episode: recordEpisode, Audience: recordAudience, Controller: "runtime.control-plane.participant-retrieval", Principal: "operator", Target: "stub", RunScope: "run:default", PolicyCuts: [2]string{"cut:old", "cut:new"}}, BeforePolicyCut: new("cut:old"), InputClass: "unsupported", Cut: "p0", Events: []runtimeEvent{}, EntryPoint: "ParticipantService.ReadStatus", Configuration: map[string]any{"apparatus": "native-local-stub", "profile": "P0", "final_sink": false}}
	before, err := s.LoadSnapshotState(ctx)
	if err != nil {
		return o, err
	}
	o.Before, err = json.Marshal(before.Snapshot)
	if err != nil {
		return o, err
	}
	o.BeforeRevision = before.Revision
	records, err := s.LoadRecords(ctx)
	if err != nil {
		return o, err
	}
	o.RecordsBefore = recordWires(records)
	o.AuditBefore, err = s.ReadAudit(ctx)
	return o, err
}
