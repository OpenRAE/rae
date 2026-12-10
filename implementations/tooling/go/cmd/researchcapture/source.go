package main

import (
	"bytes"
	"context"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	pythonProfile  = "python-reference-source/v2"
	goProfile      = "go-reference-source/v1"
	referenceRepo  = "OpenRAE/rae"
	pythonPackages = "implementations/python/packages"
	pythonRelease  = pythonPackages + "/raes/_version.py"
	goRelease      = "implementations/go/internal/base/release/release.go"
	sourceLimit    = 128 << 20
	sourceCount    = 10000
)

var (
	pythonVersion = regexp.MustCompile(`(?m)^(__version__ = ")[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?("  # x-release-please-version)$`)
	goVersion     = regexp.MustCompile(`(?m)^(const version = ")[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?(" // x-release-please-version)$`)
)

func releaseSourceDigest(name string, data []byte) (string, error) {
	pattern := pythonVersion
	switch name {
	case pythonRelease:
	case goRelease:
		pattern = goVersion
	default:
		return digest(data), nil
	}
	if !utf8.Valid(data) || bytes.Count(data, []byte("x-release-please-version")) != 1 || !pattern.Match(data) {
		return "", refusal("release-managed version source must carry exactly one marked version literal")
	}
	return digest(pattern.ReplaceAll(data, []byte("${1}release-managed${2}"))), nil
}

func (s evidenceStore) pythonSourceDigest() (string, error) {
	info, err := s.repo.Lstat(pythonPackages)
	if err != nil || !info.IsDir() {
		return "", refusal("missing or unsafe reference implementation")
	}
	names := make([]string, 0)
	err = fs.WalkDir(s.repo.FS(), pythonPackages, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(name, ".py") {
			if len(names) >= sourceCount {
				return refusal("reference implementation file count is invalid")
			}
			names = append(names, name)
		}
		return nil
	})
	if err != nil || len(names) == 0 {
		return "", refusal("reference implementation file count is invalid")
	}
	names = append(names, "implementations/python/pyproject.toml", "implementations/python/uv.lock")
	slices.Sort(names)
	return s.computePythonDigest(names)
}

func (s evidenceStore) computePythonDigest(names []string) (string, error) {
	pins := make([][2]string, 0, len(names))
	total := 0
	for _, name := range names {
		data, err := s.file(name, documentLimit, true)
		if err != nil {
			return "", refusal("unsafe reference implementation source")
		}
		total += len(data)
		if total > sourceLimit {
			return "", refusal("implementation source budget exceeded")
		}
		hash, err := releaseSourceDigest(name, data)
		if err != nil {
			return "", err
		}
		pins = append(pins, [2]string{name, hash})
	}
	encoded, err := canonical(pins, false)
	if err != nil {
		return "", err
	}
	return digest(encoded), nil
}

func sourceProfile(request string) (string, error) {
	switch request {
	case "", pythonProfile:
		return pythonProfile, nil
	case goProfile:
		return goProfile, nil
	default:
		return "", usageError("unknown source profile")
	}
}

type timedRecord struct {
	captureRecord

	at time.Time
}

func candidates(index *evidenceInventory) []captureRecord {
	records := make([]captureRecord, 0, len(index.records))
	var latest captureRecord
	for _, name := range sortedPaths(index.records) {
		record := index.records[name]
		if record.captured() {
			records = append(records, record)
		} else if latest.path == "" || compareRelease(record.number, latest.number) > 0 {
			latest = record
		}
	}
	if latest.path != "" {
		records = append(records, latest)
	}
	return records
}

func (s evidenceStore) selectCapture(ctx context.Context, index *evidenceInventory, profile string, current bool) (captureRecord, error) {
	var pythonDigest string
	if current && profile == pythonProfile {
		var err error
		pythonDigest, err = s.pythonSourceDigest()
		if err != nil {
			return captureRecord{}, err
		}
	}
	var selected []timedRecord
	for _, record := range candidates(index) {
		snapshot, _, err := s.json(text(record.manifest["snapshot_path"]), documentLimit)
		if err != nil {
			return captureRecord{}, err
		}
		state := object(snapshot["source_state"])
		if !s.matchesSource(ctx, state, profile, pythonDigest, current) {
			continue
		}
		at, err := captureDate(text(snapshot["captured_at"]), s.now())
		if err != nil {
			return captureRecord{}, err
		}
		selected = append(selected, timedRecord{captureRecord: record, at: at})
	}
	return mostRecent(selected, current)
}

func (s evidenceStore) matchesSource(ctx context.Context, state document, profile, pythonDigest string, current bool) bool {
	if profile == goProfile {
		return state["profile"] == goProfile && (!current || s.verifyGoSources(ctx, state) == nil)
	}
	if current {
		return state["profile"] == pythonProfile && state["implementation_digest"] == pythonDigest
	}
	return state["profile"] != goProfile
}

func captureDate(raw string, now time.Time) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02T15:04:05.999999999Z0700"} {
		if observed, err := time.Parse(layout, raw); err == nil {
			if !observed.After(now) {
				return observed, nil
			}
			return time.Time{}, refusal("capture date must be offset-aware and cannot be in the future")
		}
	}
	return time.Time{}, refusal("capture date must be an offset-aware timestamp")
}

func mostRecent(candidates []timedRecord, current bool) (captureRecord, error) {
	if len(candidates) == 0 {
		if current {
			return captureRecord{}, refusal("no current research capture binds the live implementation source")
		}
		return captureRecord{}, refusal("no research evidence releases")
	}
	latest := slices.MaxFunc(candidates, func(x, y timedRecord) int { return x.at.Compare(y.at) })
	selection := make([]captureRecord, 0)
	for _, candidate := range candidates {
		if candidate.at.Equal(latest.at) {
			selection = append(selection, candidate.captureRecord)
		}
	}
	if len(selection) == 2 && selection[0].captured() != selection[1].captured() && sameObservation(selection[0], selection[1]) {
		if selection[0].captured() {
			return selection[0], nil
		}
		return selection[1], nil
	}
	if len(selection) != 1 {
		return captureRecord{}, refusal("current research capture is ambiguous")
	}
	return selection[0], nil
}

func sameObservation(left, right captureRecord) bool {
	for _, key := range []string{"snapshot_sha256", "analysis_sha256"} {
		if text(left.manifest[key]) != text(right.manifest[key]) {
			return false
		}
	}
	return true
}

func (s evidenceStore) verifyGoSources(ctx context.Context, state document) error {
	if !hasKeys(state, "profile", "source_repository", "base_revision", "checkout_state", "implementation_digest", "sources") ||
		state["profile"] != goProfile || state["source_repository"] != referenceRepo ||
		!commitPattern.MatchString(text(state["base_revision"])) ||
		state["checkout_state"] != "clean" && state["checkout_state"] != "modified" {
		return refusal("capture source identity is invalid or differs from current code")
	}
	pins, err := s.goSourcePins(ctx, state)
	if err != nil {
		return err
	}
	body, err := canonical(pins, false)
	if err != nil || digest(body) != text(state["implementation_digest"]) {
		return refusal("capture source identity is invalid or differs from current code")
	}
	return nil
}

func (s evidenceStore) goSourcePins(ctx context.Context, state document) ([][3]string, error) {
	rows := values(state["sources"])
	if len(rows) == 0 || len(rows) > sourceCount {
		return nil, refusal("Go source inventory is empty or oversized")
	}
	total, previous := 0, ""
	pins := make([][3]string, 0, len(rows))
	for _, raw := range rows {
		row := object(raw)
		name := text(row["path"])
		if !hasKeys(row, "repository", "commit", "path", "sha256") || row["repository"] != referenceRepo ||
			row["commit"] != state["base_revision"] || !approvedSource(name) || name <= previous {
			return nil, refusal("Go source inventory contains invalid or duplicate inputs")
		}
		data, err := s.goSourceBytes(ctx, state, name)
		total += len(data)
		if err != nil || total > sourceLimit {
			return nil, refusal("implementation source budget exceeded or a source file is unavailable")
		}
		hash, err := releaseSourceDigest(name, data)
		if err != nil || hash != text(row["sha256"]) {
			return nil, refusal("Go source inventory differs from the checkout")
		}
		pins = append(pins, [3]string{referenceRepo, name, hash})
		previous = name
	}
	return pins, nil
}

func approvedSource(name string) bool {
	return safePath(name) && path.Clean(name) == name &&
		(strings.HasPrefix(name, "implementations/go/") || strings.HasPrefix(name, "implementations/tooling/go/") ||
			strings.HasPrefix(name, "contracts/"))
}

func (s evidenceStore) goSourceBytes(ctx context.Context, state document, name string) ([]byte, error) {
	live, err := s.file(name, documentLimit, true)
	if err != nil {
		return nil, err
	}
	if state["checkout_state"] != "clean" {
		return live, nil
	}
	recorded, err := s.gitBytes(ctx, "show", "--end-of-options", text(state["base_revision"])+":"+name)
	if err != nil || !equalSourceBytes(name, recorded, live) {
		return nil, refusal("Go source differs from its clean checkout revision")
	}
	return live, nil
}

func equalSourceBytes(name string, recorded, live []byte) bool {
	if bytes.Equal(recorded, live) {
		return true
	}
	if name != goRelease {
		return false
	}
	recordedSHA, recordedErr := releaseSourceDigest(name, recorded)
	liveSHA, liveErr := releaseSourceDigest(name, live)
	return recordedErr == nil && liveErr == nil && recordedSHA == liveSHA
}
