package module

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

type lockAdmissionFunc func([]byte) error

func (f lockAdmissionFunc) AdmitModuleSource(raw []byte) error { return f(raw) }

func TestLocalLockRejectsUnresolvedOrUnverifiedImports(t *testing.T) {
	const module = "name: child\nmodule: {id: example/child, version: 1.0.0, exports: {}}\n"
	const declaration = "name: root\nimports: [{path: child.yaml, namespace: child, "
	for _, test := range []struct {
		name, root, child string
	}{
		{"missing root", "", module},
		{"malformed root", "name: [", module},
		{"wrong imports shape", "name: root\nimports: {}\n", module},
		{"incomplete import", "name: root\nimports: [{namespace: child}]\n", module},
		{"missing child", declaration + "}]", ""},
		{"malformed child", declaration + "}]", "name: ["},
		{"missing module descriptor", declaration + "}]", "name: child\n"},
		{"unavailable version", declaration + "version: '>=2'}]", module},
		{"incorrect digest", declaration + "digest: '" + digest.SHA256([]byte("other")) + "'}]", module},
		{"unknown parameter", declaration + "parameters: {unknown: value}}]", module},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := fstest.MapFS{}
			if test.root != "" {
				files["root.yaml"] = &fstest.MapFile{Data: []byte(test.root)}
			}
			if test.child != "" {
				files["child.yaml"] = &fstest.MapFile{Data: []byte(test.child)}
			}
			if result, err := ResolveLock(t.Context(), files, "root.yaml", DefaultPolicy()); err == nil || len(result.Imports) != 0 {
				t.Fatalf("unverified input yielded lock %+v, error %v", result, err)
			}
		})
	}
}

func TestLockResolutionPreservesSourceAdmissionAndCancellation(t *testing.T) {
	files := fstest.MapFS{
		"root.yaml":  {Data: []byte("name: root\nimports: [{path: child.yaml, namespace: child}]\n")},
		"child.yaml": {Data: []byte("name: child\nmodule: {id: example/child, version: 1.0.0, exports: {}}\n")},
	}
	refusal := errors.New("source admission refused")
	for _, rejected := range []string{"root", "child"} {
		t.Run(rejected, func(t *testing.T) {
			admitter := lockAdmissionFunc(func(raw []byte) error {
				if strings.HasPrefix(string(raw), "name: "+rejected+"\n") {
					return refusal
				}
				return nil
			})
			if result, err := ResolveLock(t.Context(), files, "root.yaml", DefaultPolicy(), admitter); !errors.Is(err, refusal) || len(result.Imports) != 0 {
				t.Fatalf("refused source yielded lock %+v, error %v", result, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if result, err := ResolveLock(ctx, files, "root.yaml", DefaultPolicy()); err == nil || len(result.Imports) != 0 {
		t.Fatalf("canceled resolution yielded lock %+v, error %v", result, err)
	}
}

func TestLockfileRejectsNonRecordImports(t *testing.T) {
	for _, raw := range []string{`{"imports":{}}`, `{"imports":["child"]}`} {
		if result, err := DecodeLockfile([]byte(raw)); err == nil || len(result.Imports) != 0 {
			t.Fatalf("invalid imports yielded lock %+v, error %v", result, err)
		}
	}
}
