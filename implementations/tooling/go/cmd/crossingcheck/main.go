package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path"
	"slices"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	status := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}

func run(ctx context.Context, args []string, out, diagnostic io.Writer) int {
	flags := flag.NewFlagSet("crossingcheck", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	repo := flags.String("repo-root", "/bundle", "admitted source root")
	if err := flags.Parse(args); err != nil || flags.NArg() < 1 {
		_, _ = fmt.Fprintln(diagnostic, "usage: crossingcheck [--repo-root DIR] generate|models|multi|admit --output-dir DIR")
		return 2
	}
	action := flags.Arg(0)
	options := flag.NewFlagSet(action, flag.ContinueOnError)
	options.SetOutput(io.Discard)
	output := options.String("output-dir", "/output", "private output directory")
	input := options.String("input-dir", "/inputs", "private comparison input directory")
	authenticity := options.Bool("require-authenticity", false, "require authenticated evidence")
	if err := options.Parse(flags.Args()[1:]); err != nil || options.NArg() != 0 || !slices.Contains([]string{"generate", termModels, "multi", "admit", "mapping"}, action) {
		_, _ = fmt.Fprintln(diagnostic, "crossingcheck: invalid operation")
		return 2
	}
	root, err := openRoot(*repo)
	if err != nil {
		_, _ = fmt.Fprintln(diagnostic, "crossingcheck: source inputs unavailable")
		return 1
	}
	defer func() { _ = root.Close() }()
	files, err := executeStage(ctx, root, action, *input, *authenticity)
	if err == nil {
		err = writeStage(*output, files)
	}
	if err != nil {
		_, _ = fmt.Fprintln(diagnostic, "crossingcheck: evidence admission failed")
		return 1
	}
	return stageReport(files, out)
}

func executeStage(ctx context.Context, root *os.Root, action, input string, authenticity bool) (map[string][]byte, error) {
	if action == "mapping" {
		return mappingBundle(ctx, root, input)
	}
	if action != "admit" {
		files, err := generateBundle(ctx, root, action == "multi")
		if err != nil {
			return nil, err
		}
		if action == termModels {
			retainModels(files)
		}
		return files, nil
	}
	inputs, decisions, err := readMachineInputs(ctx, root, input)
	if err != nil {
		return nil, err
	}
	machine, corpus, err := admitMachine(ctx, root, inputs, decisions, authenticity)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for name, raw := range machine {
		files["machine/"+name] = raw
	}
	for name, raw := range corpus {
		files["corpus/"+name] = raw
	}
	return files, nil
}

func readMachineInputs(ctx context.Context, root *os.Root, name string) (map[string][]byte, map[string]nativeDecision, error) {
	expected, err := generateBundle(ctx, root, false)
	if err != nil {
		return nil, nil, err
	}
	input, err := openRoot(name)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = input.Close() }()
	files := map[string][]byte{}
	names := map[string]bool{}
	if err = readModelInputs(input, expected, files, names); err != nil {
		return nil, nil, err
	}
	baseline, err := readDecision(input, termBaseline)
	if err != nil {
		return nil, nil, err
	}
	decisions, err := readComparisons(input, names, !*baseline.Equivalent)
	if err != nil {
		return nil, nil, err
	}
	directory, err := input.Open(".")
	if err != nil {
		return nil, nil, err
	}
	entries, err := directory.ReadDir(-1)
	_ = directory.Close()
	if err != nil {
		return nil, nil, err
	}
	if len(entries) != len(names) {
		return nil, nil, invalid(errorInvalidComparisonInventory)
	}
	for _, e := range entries {
		if !names[e.Name()] || !e.Type().IsRegular() {
			return nil, nil, invalid(errorInvalidComparisonInventory)
		}
	}
	return files, decisions, nil
}

func readDecision(root *os.Root, id string) (nativeDecision, error) {
	raw, err := readFile(root, "comparison-"+id+termJSON, 2<<20)
	if err != nil {
		return nativeDecision{}, err
	}
	doc, err := decodeObject(raw, 2<<20)
	if err != nil || len(doc) != 2 {
		return nativeDecision{}, invalid(errorInvalidCheckerDecision)
	}
	if _, ok := doc["equivalent"].(bool); !ok {
		return nativeDecision{}, invalid(errorInvalidCheckerDecision)
	}
	if _, ok := doc["formula"]; !ok {
		return nativeDecision{}, invalid(errorInvalidCheckerDecision)
	}
	var decision nativeDecision
	if err = json.Unmarshal(raw, &decision); err != nil || decision.Equivalent == nil {
		return nativeDecision{}, invalid(errorInvalidCheckerDecision)
	}
	return decision, nil
}

func writeStage(name string, files map[string][]byte) error {
	root, err := openRoot(name)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for name, raw := range files {
		folder := path.Dir(name)
		if folder != "." {
			if folder != "machine" && folder != "corpus" {
				return invalid("unsafe stage output")
			}
			if err = root.MkdirAll(folder, 0700); err != nil {
				return err
			}
		}
		dir, err := root.OpenRoot(folder)
		if err != nil {
			return err
		}
		err = writeBundle(dir, map[string][]byte{path.Base(name): raw})
		_ = dir.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func stageReport(files map[string][]byte, out io.Writer) int {
	pins := map[string]string{}
	for name, raw := range files {
		pins[name] = digest(raw)
	}
	if err := json.NewEncoder(out).Encode(map[string]any{termVersion: 1, "files": pins}); err != nil {
		return 1
	}
	return 0
}

func retainModels(files map[string][]byte) {
	for name := range files {
		if !slices.Contains([]string{termAbstractAut, termConcreteAut, "abstract.json", "concrete.json", termManifestJSON}, name) {
			delete(files, name)
		}
	}
}

func readModelInputs(input *os.Root, expected, files map[string][]byte, names map[string]bool) error {
	for name := range expected {
		raw, err := readFile(input, name, 2<<20)
		if err != nil {
			return err
		}
		files[name] = raw
		names[name] = true
	}
	return nil
}

func readComparisons(input *os.Root, names map[string]bool, negative bool) (map[string]nativeDecision, error) {
	decisions := map[string]nativeDecision{}
	for _, job := range comparisonJobs(negative) {
		decision, err := readDecision(input, job.ID)
		if err != nil {
			return nil, err
		}
		decisions[job.ID] = decision
		names["comparison-"+job.ID+termJSON] = true
	}
	return decisions, nil
}
