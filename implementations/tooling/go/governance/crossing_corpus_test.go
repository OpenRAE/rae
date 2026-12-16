package governance

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

type crossingAlwaysPositive struct{ calls int }

func (c *crossingAlwaysPositive) compare(context.Context, []byte, []byte, string, bool) (crossingComparison, error) {
	c.calls++
	return crossingComparison{Equivalent: true}, nil
}

type crossingBrokenChecker struct{}

func (crossingBrokenChecker) compare(context.Context, []byte, []byte, string, bool) (crossingComparison, error) {
	return crossingComparison{}, errors.New("checker unavailable")
}

func TestCrossingCorpusRejectsAlwaysPositiveAndBrokenCheckers(t *testing.T) {
	root, _ := filepath.Abs("../../../..")
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.root.Close() }()
	positive := &crossingAlwaysPositive{}
	if _, err = buildCrossingCorpus(t.Context(), repo, positive); err == nil {
		t.Fatal("always-positive checker admitted")
	}
	if positive.calls != 5 {
		t.Fatalf("required controls did not stop at first negative: %d calls", positive.calls)
	}
	if _, err = buildCrossingCorpus(t.Context(), repo, crossingBrokenChecker{}); err == nil {
		t.Fatal("tool failure became a result")
	}
}

func TestCrossingCorpusInventoryAndUnsignedEvidenceAreRefused(t *testing.T) {
	for _, bundle := range []map[string][]byte{{}, {"../escape": []byte("x")}, {"manifest.json": []byte("{}")}} {
		if err := admitCrossingCorpus(nil, bundle, nil, false); err == nil {
			t.Fatal("incomplete or escaping inventory accepted")
		}
	}
	if err := admitCrossingCorpus(nil, nil, nil, true); err == nil || !strings.Contains(err.Error(), "unsigned") {
		t.Fatal("unsigned corpus satisfied authenticity policy")
	}
	if err := admitCrossingMachine(nil, nil, nil, nil, true); err == nil || !strings.Contains(err.Error(), "unsigned") {
		t.Fatal("unsigned machine result satisfied authenticity policy")
	}
}
