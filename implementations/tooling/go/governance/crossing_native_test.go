package governance

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCrossingPinnedProofAdapterRejectsAnUnboundExecutable(t *testing.T) {
	root, _ := filepath.Abs("../../../..")
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	file := filepath.Join(t.TempDir(), "tool")
	//nolint:gosec // G306: the private protocol test fixture must be executable by its owner.
	if err = os.WriteFile(file, []byte("not a proof tool"), 0700); err != nil {
		t.Fatal(err)
	}
	request := ResearchRequest{Root: root, ProofToolPath: file, ProofToolSHA256: researchDigest([]byte("different"))}
	if _, err = openCrossingChecker(t.Context(), repo, request); err == nil {
		t.Fatal("wrong executable digest accepted")
	}
	request.ProofToolSHA256 = researchDigest([]byte("not a proof tool"))
	request.ProofToolPath = "relative"
	if _, err = openCrossingChecker(t.Context(), repo, request); err == nil {
		t.Fatal("relative proof tool accepted")
	}
}

func TestCrossingCalibrationInventoryKeepsDistinctRelationExpectations(t *testing.T) {
	cases, err := crossingCalibrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 3 || cases[0].id != "finite-stutter" || cases[1].id != "weak-choice" || cases[2].id != "internal-divergence" {
		t.Fatal("calibration inventory changed")
	}
	want := [][4]bool{{false, true, true, true}, {false, true, false, false}, {false, true, true, false}}
	for i, row := range cases {
		if row.expected != want[i] {
			t.Fatal("calibration relation collapsed")
		}
		for _, raw := range [][]byte{row.left, row.right} {
			if _, err = parseCrossingAUT(raw, false, 512, 65536); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCrossingNativePinnedAdapterCalibration(t *testing.T) {
	path := os.Getenv("RAES_CROSSING_TEST_PROOF_PATH")
	digest := os.Getenv("RAES_CROSSING_TEST_PROOF_SHA256")
	if path == "" && digest == "" {
		t.Skip("explicit admitted proof adapter required")
	}
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	checker, err := openCrossingChecker(t.Context(), repo, ResearchRequest{ProofToolPath: path, ProofToolSHA256: digest})
	if err != nil {
		t.Fatal(err)
	}
	defer checker.close()
	calibrations, err := crossingCalibrations()
	if err != nil {
		t.Fatal(err)
	}
	calibration := calibrations[0]
	result, err := checker.compare(t.Context(), calibration.left, calibration.right, "dpbranching-bisim", false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Equivalent != calibration.expected[3] {
		t.Fatal("native calibration decision changed")
	}
}
