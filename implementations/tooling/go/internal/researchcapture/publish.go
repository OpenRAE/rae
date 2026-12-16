package researchcapture

import (
	"context"
	"io"
	"math/big"
	"os/exec"
	"path"
	"strings"
	"time"
)

func (s evidenceStore) publish(ctx context.Context, opts captureOptions) (string, error) {
	if err := s.cleanDev(ctx); err != nil {
		return "", err
	}
	index, err := s.inventory(ctx, publishCommand)
	if err != nil {
		return "", err
	}
	if retentionErr := index.requireRetention(""); retentionErr != nil {
		return "", retentionErr
	}
	profile, err := sourceProfile(opts.sourceProfile)
	if err != nil {
		return "", err
	}
	record, err := s.selectCapture(ctx, index, profile, opts.sourceInventorySHA, true)
	if err != nil {
		return "", err
	}
	if !record.captured() {
		return "", refusal("integration publication requires a content-addressed capture")
	}
	if profile == goProfile {
		report, replayErr := s.replayRecord(ctx, record, opts, "source-bound")
		if replayErr != nil {
			return "", replayErr
		}
		if !passingReplay(report) {
			return "", refusal("Go publication requires passing source-bound validation")
		}
	}
	return s.writePublication(ctx, index, record)
}

func passingReplay(report document) bool {
	if len(values(report["findings"])) != 0 {
		return false
	}
	for _, item := range object(report["cases"]) {
		if object(item)["validation"] != validationPassed {
			return false
		}
	}
	return true
}

func (s evidenceStore) cleanDev(ctx context.Context) error {
	branch, err := s.git(ctx, "branch", "--show-current")
	if err != nil || branch != "dev" {
		return refusal("numbered evidence publication is allowed only on the dev integration branch")
	}
	dirty, err := s.git(ctx, "status", "--porcelain")
	if err != nil || dirty != "" {
		return refusal("publication requires a clean integrated checkout")
	}
	return nil
}

func (s evidenceStore) git(ctx context.Context, args ...string) (string, error) {
	output, err := s.gitBytes(ctx, args...)
	return strings.TrimSpace(string(output)), err
}

func (s evidenceStore) gitBytes(ctx context.Context, args ...string) ([]byte, error) {
	return s.gitBytesWithin(ctx, documentLimit, args...)
}

func (s evidenceStore) gitBytesWithin(ctx context.Context, limit int64, args ...string) ([]byte, error) {
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	prefix := []string{"-C", s.root, "--no-replace-objects", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}
	command := exec.CommandContext(bounded, "/usr/bin/git", append(prefix, args...)...) // #nosec G204 -- Fixed Git operations and a checkout directory.
	command.Env = []string{"PATH=/usr/bin", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1"}
	pipe, err := command.StdoutPipe()
	if err != nil || command.Start() != nil {
		return nil, refusal("Git evidence command could not start")
	}
	output, readErr := io.ReadAll(io.LimitReader(pipe, limit+1))
	if readErr != nil || int64(len(output)) > limit {
		_ = command.Process.Kill()
		_ = command.Wait()
		return nil, refusal("Git evidence command returned oversized or unreadable output")
	}
	return output, command.Wait()
}

func (s evidenceStore) writePublication(ctx context.Context, index *evidenceInventory, selected captureRecord) (string, error) {
	largest, existing, err := s.publicationState(index, selected.path)
	if err != nil {
		return "", err
	}
	if existing != "" {
		return existing, nil
	}
	if checkoutErr := s.cleanDev(ctx); checkoutErr != nil {
		return "", checkoutErr
	}
	current, err := s.file(selected.path, documentLimit, true)
	if err != nil || digest(current) != selected.digest {
		return "", refusal("publication receipt has a stale capture pin")
	}
	number, ok := new(big.Int).SetString(largest[0], 10)
	if !ok {
		return "", refusal("no previous research evidence releases")
	}
	number.Add(number, big.NewInt(1))
	major := number.String()
	name := path.Join(s.family.folder(), "publications", "v"+major+".json")
	body, err := canonical(document{revisionKey: major + ".0.0", capturePath: selected.path, captureSHA: selected.digest}, true)
	if err != nil {
		return "", err
	}
	return name, s.exclusiveReceipt(name, body)
}

func (s evidenceStore) publicationState(index *evidenceInventory, selected string) (releaseNumber, string, error) {
	var greatest releaseNumber
	if s.family.name == crossingFamily {
		greatest = releaseNumber{"0", "0", "0"}
	}
	for _, record := range index.records {
		if !record.captured() && compareRelease(record.number, greatest) > 0 {
			greatest = record.number
		}
	}
	dir := path.Join(s.family.folder(), "publications")
	entries, err := s.entries(dir, true)
	if err != nil {
		return greatest, "", err
	}
	seen := map[string]bool{}
	existing := ""
	for _, file := range jsonPaths(dir, entries) {
		receipt, _, err := s.json(file, receiptLimit)
		if err != nil {
			return greatest, "", err
		}
		number, capture, err := checkPublication(index, file, receipt, seen)
		if err != nil {
			return greatest, "", err
		}
		if capture == selected {
			existing = file
		}
		if compareRelease(number, greatest) > 0 {
			greatest = number
		}
	}
	return greatest, existing, nil
}

func checkPublication(index *evidenceInventory, filename string, receipt document, seen map[string]bool) (releaseNumber, string, error) {
	if !hasKeys(receipt, revisionKey, capturePath, captureSHA) {
		return releaseNumber{}, "", refusal("invalid evidence publication receipt")
	}
	number, err := releaseRevision(text(receipt[revisionKey]))
	if err != nil || number[1] != "0" || number[2] != "0" || path.Base(filename) != "v"+number[0]+".json" {
		return number, "", refusal("publication receipt filename must match its major release number")
	}
	name := text(receipt[capturePath])
	if seen[name] {
		return number, "", refusal("publication receipts must have unique revisions and captures")
	}
	seen[name] = true
	record, exists := index.records[name]
	if !exists || record.digest != text(receipt[captureSHA]) {
		return number, "", refusal("publication receipt has a stale capture pin")
	}
	return number, name, nil
}
