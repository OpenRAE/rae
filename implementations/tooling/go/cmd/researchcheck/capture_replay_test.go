package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestCaptureReplayFailureReportsOnlyTheClassifiedCode(t *testing.T) {
	for _, spec := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("private wrapper: %w", fault.New(fault.Operational, "crossing-proof-adapter-failed", errors.New("private payload"))), "researchcheck: capture replay failed: crossing-proof-adapter-failed\n"},
		{errors.New("private payload"), "researchcheck: capture replay could not complete\n"},
		{nil, "researchcheck: capture replay could not complete\n"},
	} {
		var stderr bytes.Buffer
		writeCaptureReplayFailure(&stderr, spec.err)
		if stderr.String() != spec.want {
			t.Fatalf("diagnostic = %q, want %q", stderr.String(), spec.want)
		}
	}
}

func TestCaptureReplayRefusesMalformedRequests(t *testing.T) {
	t.Parallel()
	const valid = `{"version":1,"family":"specification-coverage","mode":"recorded","bundle_root":"/bundle","manifest_path":"docs/research/specification-coverage/bundles/example.json","source_roots":{"OpenRAE/rae":"/bundle"}}`
	for _, spec := range []struct{ name, input string }{
		{"duplicate", strings.TrimSuffix(valid, "}") + `,"version":1}`},
		{"unknown-version", strings.Replace(valid, `"version":1`, `"version":3`, 1)},
		{"unknown-family", strings.Replace(valid, `"family":"specification-coverage"`, `"family":"other"`, 1)},
		{"unknown-mode", strings.Replace(valid, `"recorded"`, `"execute"`, 1)},
		{"escaping-manifest", strings.Replace(valid, "bundles/example.json", "../../outside.json", 1)},
		{"wrong-source-root", strings.Replace(valid, `"OpenRAE/rae":"/bundle"`, `"OpenRAE/rae":"/outside"`, 1)},
		{"trailing", valid + `{}`},
		{"unknown-member", strings.TrimSuffix(valid, "}") + `,"command":"anything"}`},
	} {
		t.Run(spec.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := runCaptureReplay(context.Background(), strings.NewReader(spec.input), &stdout, &stderr); code != 2 || stdout.Len() != 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestCaptureReplayVersionTwoAdmitsOnlyPinnedNamedTools(t *testing.T) {
	const header = `{"version":2,"family":"formal-semantic-validation","mode":"source-bound","bundle_root":"/bundle","manifest_path":"docs/research/formal-semantic-validation/bundles/example.json","source_roots":{"OpenRAE/rae":"/bundle"},"tools":`
	pin := strings.Repeat("a", 64)
	observer := `{"observer":{"path":"/tools/observer","sha256":"` + pin + `"}}`
	request, err := readCaptureReplay(strings.NewReader(header + observer + `}`))
	if err != nil || request.ObserverPath != "/tools/observer" || request.ObserverSHA256 != pin {
		t.Fatalf("valid named observer: %+v, %v", request, err)
	}
	for name, tools := range map[string]string{
		"no-observer":   `{"solver":{"path":"/tools/solver","sha256":"` + pin + `"}}`,
		"other-name":    strings.ReplaceAll(observer, "observer", "program"),
		"other-path":    strings.Replace(observer, "/tools/observer", "/tmp/observer", 1),
		"uppercase-pin": strings.Replace(observer, pin, strings.ToUpper(pin), 1),
		"short-pin":     strings.Replace(observer, pin, "abcd", 1),
		"extra-member":  strings.Replace(observer, `"path":`, `"command":"run","path":`, 1),
		"empty":         `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readCaptureReplay(strings.NewReader(header + tools + `}`)); err == nil {
				t.Fatal("unapproved tool request admitted")
			}
		})
	}
}

func TestCrossingCaptureReplayRequiresItsIndependentProofTool(t *testing.T) {
	pin := strings.Repeat("a", 64)
	header := `{"version":2,"family":"participant-crossing","mode":"collect","bundle_root":"/bundle","manifest_path":"docs/research/participant-crossing/protocols/v1.json","source_roots":{"OpenRAE/rae":"/bundle"},"tools":`
	tools := `{"observer":{"path":"/tools/observer","sha256":"` + pin + `"},"proof":{"path":"/tools/proof","sha256":"` + pin + `"}}`
	request, err := readCaptureReplay(strings.NewReader(header + tools + `}`))
	if err != nil || request.ProofToolPath != "/tools/proof" || request.Mode != "capture-collect" {
		t.Fatalf("%+v %v", request, err)
	}
	for _, invalid := range []string{strings.Replace(tools, `"proof"`, `"other"`, 1), strings.Replace(tools, `/tools/proof`, `/tmp/proof`, 1), `{"observer":{"path":"/tools/observer","sha256":"` + pin + `"}}`} {
		if _, err = readCaptureReplay(strings.NewReader(header + invalid + `}`)); err == nil {
			t.Fatal("unapproved crossing tools admitted")
		}
	}
	if _, err = readCaptureReplay(strings.NewReader(strings.ReplaceAll(header, "participant-crossing", "formal-semantic-validation") + tools + `}`)); err == nil {
		t.Fatal("proof tool admitted for another family")
	}
}
