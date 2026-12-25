package parity

import (
	"bytes"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/profile"
)

func recordedIntendedUse(t *testing.T) []Case {
	t.Helper()
	cases, err := loadTestCases()
	if err != nil {
		t.Fatal(err)
	}
	var selected []Case
	for _, c := range cases {
		if c.Key() == keyIntendedUse {
			selected = append(selected, c)
		}
	}
	return selected
}

func TestRecordedAssessmentsMatchTheirPublication(t *testing.T) {
	const claim = "Runtime-owned startup reconciliation and linked administrative resolution of indeterminate operations."
	claims := 0
	for _, c := range recordedIntendedUse(t) {
		raw := expectedResult(t, c)
		if _, err := assessmentComparison(raw, recordedAssessment); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
		if !bytes.Contains(raw, []byte(claim)) {
			continue
		}
		claims++
		for name, changed := range map[string][]byte{
			"changed claim":    bytes.Replace(raw, []byte(claim), []byte("Another claim."), 1),
			"changed evidence": bytes.Replace(raw, []byte("control_plane_recovery.py"), []byte("other.py"), 1),
			"later revision":   bytes.ReplaceAll(raw, []byte(recordedAssessment), []byte(profile.CurrentAssessmentRevision)),
		} {
			if _, err := assessmentComparison(changed, recordedAssessment); err == nil {
				t.Errorf("%s: the comparison accepted a %s", c.Name, name)
			}
		}
		if _, err := compareCaseResults(c, raw, raw); err == nil {
			t.Errorf("%s: a runner result with the retained assessment was accepted", c.Name)
		}
	}
	if claims == 0 {
		t.Fatal("no recorded result reports the recovery claim")
	}
}
