package authoring

import (
	"encoding/json"
	"sync"
	"testing"
)

// TestIntendedUseProfilesKeepsTheSharedCatalog checks that a profile request
// does not write its evidence defaults into the catalog that concurrent
// requests share. The race detector reports a shared write.
func TestIntendedUseProfilesKeepsTheSharedCatalog(t *testing.T) {
	s, err := New(Options{Release: "12.0.0"})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	before := catalogEvidenceWithoutContract(s)
	if before == 0 {
		t.Fatal("the packaged assessment has no evidence without a contract_id; the test checks nothing")
	}
	listing, err := s.IntendedUseProfiles("")
	if err != nil {
		t.Fatalf("IntendedUseProfiles(\"\") error = %v", err)
	}
	var summary struct {
		Profiles []struct {
			ID string `json:"profile_id"`
		} `json:"profiles"`
	}
	if err = json.Unmarshal([]byte(listing), &summary); err != nil || len(summary.Profiles) == 0 {
		t.Fatalf("profile listing = %q, error = %v", listing, err)
	}
	var group sync.WaitGroup
	for range 4 {
		for _, profile := range summary.Profiles {
			group.Go(func() {
				if _, err := s.IntendedUseProfiles(profile.ID); err != nil {
					t.Errorf("IntendedUseProfiles(%q) error = %v", profile.ID, err)
				}
			})
		}
	}
	group.Wait()
	if after := catalogEvidenceWithoutContract(s); after != before {
		t.Errorf("catalog evidence without contract_id = %d after the requests, want %d", after, before)
	}
}

func catalogEvidenceWithoutContract(s *Service) int {
	count := 0
	for _, concern := range keyed(s.completeness.assessment["concerns"]) {
		for _, raw := range listValues(concern["evidence"]) {
			if evidence, ok := raw.(map[string]any); ok {
				if _, present := evidence["contract_id"]; !present {
					count++
				}
			}
		}
	}
	return count
}
