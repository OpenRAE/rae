package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
	"github.com/OpenRAE/rae/implementations/go/runtime/command"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

func storeRunner(ctx context.Context, c Case) (json.RawMessage, error) {
	root, err := os.MkdirTemp("", "raes-parity-store-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(root) }()
	if setupErr := prepareStoreCase(ctx, root, c.Files); setupErr != nil {
		return nil, setupErr
	}
	args, err := storeArguments(root, c.Args)
	if err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	status := command.Run(ctx, append([]string{runtimeCommand, "store"}, args...), authoring.Streams{Out: &stdout, Err: io.Discard}, recordedReleaseVersion)
	result := struct {
		ExitCode int     `json:"exit_code"`
		Stdout   *string `json:"stdout"`
	}{ExitCode: status}
	if stdout.Len() != 0 {
		result.Stdout = new(strings.TrimSpace(stdout.String()))
	}
	return json.Marshal(result)
}

func storeArguments(root string, original []string) ([]string, error) {
	if len(original) < 3 || original[0] != runtimeCommand || original[1] != "store" {
		return nil, errStoreFixture
	}
	args := slices.Clone(original[2:])
	pathCount := 2
	if args[0] == "check" {
		pathCount = 1
	}
	if len(args) <= pathCount {
		return nil, errStoreFixture
	}
	for i := 1; i <= pathCount; i++ {
		if !filepath.IsLocal(args[i]) {
			return nil, errStoreFixture
		}
		args[i] = filepath.Join(root, args[i])
	}
	return args, nil
}

var errStoreFixture = errors.New("invalid runtime store fixture")

func prepareStoreCase(ctx context.Context, root string, files map[string][]byte) error {
	if err := writeStoreInputs(root, files); err != nil {
		return err
	}
	raw, hasSetup := files["setup.json"]
	if !hasSetup {
		return nil
	}
	var setup struct {
		Store    string     `json:"store"`
		Commands [][]string `json:"commands"`
	}
	if err := json.Unmarshal(raw, &setup); err != nil || !filepath.IsLocal(setup.Store) {
		return errStoreFixture
	}
	if err := initializeStoreFixture(ctx, filepath.Join(root, setup.Store)); err != nil {
		return err
	}
	for _, command := range setup.Commands {
		args, err := storeArguments(root, command)
		if err != nil {
			return err
		}
		if store.RunMaintenance(ctx, args, io.Discard, io.Discard) != 0 {
			return errStoreFixture
		}
	}
	return nil
}

func initializeStoreFixture(ctx context.Context, path string) (err error) {
	s, err := store.NewSQLite(path)
	if err != nil {
		return err
	}
	lease, err := s.Acquire(ctx, "target:stub")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close(), lease.Close()) }()
	return s.AdmitRuntime(ctx, "target:stub", "run:parity")
}

func writeStoreInputs(root string, files map[string][]byte) error {
	for path, data := range files {
		if path == "setup.json" {
			continue
		}
		if !filepath.IsLocal(path) {
			return errStoreFixture
		}
		destination := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(destination, data, 0o600); err != nil {
			return err
		}
	}
	return nil
}
