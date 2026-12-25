package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

// The recorded inputs came from the Python implementation at one revision.
// That implementation left the repository, so the recordings are fixed.
func TestFormalRecordingsAreFixed(t *testing.T) {
	const revision = "52991af161e94e34b32cab009b0b47c5884eed5b"
	for name, recording := range map[string]struct {
		raw    []byte
		digest string
	}{
		"formatting":         {formalModelLayout, "0f44285481c08d07c33a737a92425289942edcfa19bbe45f31733485fb880f40"},
		"participant inputs": {formalParticipantInputs, "780c412f22b99df3820e82445b0fa41093dfdda5b69c54f55f6cf532c6c6c0ab"},
	} {
		t.Run(name, func(t *testing.T) {
			var metadata struct {
				Version  int    `json:"version"`
				Revision string `json:"recorded_revision"`
			}
			if err := json.Unmarshal(recording.raw, &metadata); err != nil {
				t.Fatal(err)
			}
			if metadata.Version != 2 || metadata.Revision != revision {
				t.Errorf("recording identity = %+v; want version 2 at %s", metadata, revision)
			}
			sum := sha256.Sum256(recording.raw)
			if got := hex.EncodeToString(sum[:]); got != recording.digest {
				t.Errorf("recording digest = %s; want %s", got, recording.digest)
			}
		})
	}
}
