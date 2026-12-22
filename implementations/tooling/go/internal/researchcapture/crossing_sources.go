package researchcapture

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
)

// The build job approves these bytes together with the executable digests.
// A plain go-list inventory supplies names only and cannot bind an old binary
// to the source files read later by a capture producer.
func crossingApprovedProjectPins(ctx context.Context, opts captureOptions) (map[string]string, error) {
	pins := map[string]string{}
	for file, sha := range opts.buildClosures {
		raw, err := readBuildClosure(file, sha)
		if err != nil {
			return nil, err
		}
		if err = crossingClosurePins(ctx, raw, pins); err != nil {
			return nil, err
		}
	}
	return pins, nil
}
func crossingClosurePins(ctx context.Context, raw []byte, pins map[string]string) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row struct {
			ProjectPins map[string]string `json:"RAESProjectPins"`
		}
		if err := decoder.Decode(&row); err != nil {
			return refusal("invalid approved crossing build inventory")
		}
		if err := crossingMergeProjectPins(pins, row.ProjectPins); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != io.EOF {
		return refusal("trailing approved crossing build data")
	}
	return nil
}
func crossingCheckProjectPins(inventory document, pins map[string]string) error {
	rows := values(inventory["project_files"])
	if len(rows) == 0 || len(rows) != len(pins) {
		return refusal("approved crossing build source inventory is incomplete")
	}
	seen := map[string]bool{}
	for _, value := range rows {
		row := object(value)
		name := text(row[pathField])
		if seen[name] || pins[name] == "" || pins[name] != text(row[sha256Field]) {
			return refusal("crossing build source differs from the approved executing bytes")
		}
		seen[name] = true
	}
	return nil
}

func crossingApprovedBuildRecord(ctx context.Context, opts captureOptions) (document, error) {
	var selected document
	for file, sha := range opts.buildClosures {
		raw, err := readBuildClosure(file, sha)
		if err != nil {
			return nil, err
		}
		selected, err = crossingClosureBuildRecord(ctx, raw, selected)
		if err != nil {
			return nil, err
		}
	}
	if selected == nil {
		return nil, refusal("crossing build compiler identity is missing")
	}
	return selected, nil
}

func crossingMergeProjectPins(pins, added map[string]string) error {
	for name, sha := range added {
		if !approvedSource(name) || !digestPattern.MatchString(sha) || pins[name] != "" && pins[name] != sha {
			return refusal("invalid or conflicting crossing build source pin")
		}
		pins[name] = sha
		if len(pins) > sourceCount {
			return refusal("crossing build source inventory exceeds its limit")
		}
	}
	return nil
}

func crossingClosureBuildRecord(ctx context.Context, raw []byte, selected document) (document, error) {
	var err error
	var identity string
	if selected != nil {
		body, encodeErr := canonical(selected, false)
		if encodeErr != nil {
			return nil, encodeErr
		}
		identity = digest(body)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	for decoder.More() {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		var row struct {
			Inputs document `json:"RAESBuildInputs"`
		}
		if err = decoder.Decode(&row); err != nil {
			return nil, refusal("crossing build lacks its approved compiler input record")
		}
		if len(row.Inputs) == 0 {
			continue
		}
		body, encodeErr := crossingBuildRecordBytes(row.Inputs)
		if encodeErr != nil {
			return nil, encodeErr
		}
		if identity != "" && identity != digest(body) {
			return nil, refusal("crossing build compiler input records disagree")
		}
		selected, identity = row.Inputs, digest(body)
	}
	return selected, nil
}

func crossingBuildRecordBytes(record document) ([]byte, error) {
	body, err := canonical(record, false)
	if err != nil {
		return nil, err
	}
	if len(body) > documentLimit {
		return nil, refusal("crossing compiler input record exceeds its limit")
	}
	return body, nil
}
