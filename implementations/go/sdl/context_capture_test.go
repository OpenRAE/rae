package sdl

import (
	"testing"
)

func TestNativePhaseFacadesKeepTheirIssuingOwner(t *testing.T) {
	scenario, err := Parse([]byte("name: example\n"), DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	family, err := AdmitFamily(scenario)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := Instantiate(family, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AdmitInstantiated(instance); err != nil {
		t.Fatalf("native concrete phase refused: %v", err)
	}
	if _, err := AdmitInstantiated(family); err == nil {
		t.Fatal("family acquired concrete provenance")
	}
	if _, err := AdmitFamily(nil); err == nil {
		t.Fatal("nil family owner accepted")
	}
	if _, err := AdmitInstantiated(nil); err == nil {
		t.Fatal("nil concrete owner accepted")
	}
}
