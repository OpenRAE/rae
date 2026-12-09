package verification

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
)

const shardAlgorithm = "sha256-nodeid-v1"

type shardScope struct {
	SourceSHA       *string  `json:"source_sha"`
	SuiteExpression *string  `json:"suite_expression"`
	Count           int      `json:"shard_count"`
	NodeIDs         []string `json:"node_ids"`
}

type manifest struct {
	shardScope

	Algorithm string `json:"algorithm_version"`
	Index     *int   `json:"shard_index"`
}

type shardEvidence struct {
	shardScope

	Manifests []manifest `json:"manifests"`
}

func runShards(lane string, stdin io.Reader, stdout, stderr io.Writer) int {
	raw, err := io.ReadAll(io.LimitReader(stdin, outputLimit+1))
	if err != nil || len(raw) > outputLimit || !json.Valid(raw) || !validJSON(raw, 0) {
		_, _ = fmt.Fprintln(stderr, "goverify: invalid shard JSON")
		return 1
	}
	var result any
	if lane == laneShardPlan {
		result, err = planShard(raw)
	} else {
		err = checkPartition(raw)
		result = struct {
			Status string `json:"status"`
		}{statusPassed}
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "goverify:", err)
		return 1
	}
	if err := json.NewEncoder(stdout).Encode(result); err != nil {
		return 1
	}
	return 0
}

func planShard(raw []byte) (manifest, error) {
	var plan manifest
	if err := jsonv2.Unmarshal(raw, &plan, jsontext.AllowDuplicateNames(true)); err != nil || !validScope(plan.shardScope) || !validIndex(plan.Index, plan.Count) {
		return manifest{}, errors.New("invalid shard selection, scope, or manifest fields")
	}
	plan.Algorithm = shardAlgorithm
	owned := make([]string, 0)
	seen := map[string]bool{}
	for _, id := range plan.NodeIDs {
		if id == "" || seen[id] {
			return manifest{}, errors.New("empty or duplicate canonical identity")
		}
		seen[id] = true
		if shardOwner(id, plan.Count) == *plan.Index {
			owned = append(owned, id)
		}
	}
	plan.NodeIDs = owned
	return plan, nil
}

func validScope(scope shardScope) bool {
	return scope.Count >= 1 && scope.Count <= 64 && scope.SourceSHA != nil && scope.SuiteExpression != nil && scope.NodeIDs != nil
}

func validIndex(index *int, count int) bool {
	return index != nil && *index >= 0 && *index < count
}

func shardOwner(id string, count int) int {
	hash := sha256.Sum256([]byte(id))
	var remainder int
	for _, digit := range hash {
		remainder = (256*remainder + int(digit)) % count
	}
	return remainder
}

func checkPartition(raw []byte) error {
	var evidence shardEvidence
	if err := jsonv2.Unmarshal(raw, &evidence, jsontext.AllowDuplicateNames(true)); err != nil || !validScope(evidence.shardScope) {
		return errors.New("invalid canonical shard evidence")
	}
	if len(evidence.NodeIDs) == 0 || len(evidence.Manifests) != evidence.Count {
		return errors.New("canonical inventory or shard manifest set is incomplete")
	}
	remaining := map[string]bool{}
	for _, id := range evidence.NodeIDs {
		if id == "" || remaining[id] {
			return errors.New("empty or duplicate canonical identity")
		}
		remaining[id] = true
	}
	indices := make([]bool, evidence.Count)
	for _, shard := range evidence.Manifests {
		if err := consumeShard(evidence.shardScope, shard, indices, remaining); err != nil {
			return err
		}
	}
	if len(remaining) != 0 || slices.Contains(indices, false) {
		return errors.New("shard union does not equal the canonical suite")
	}
	return nil
}

func consumeShard(canonical shardScope, shard manifest, indices []bool, remaining map[string]bool) error {
	if !validScope(shard.shardScope) || !validIndex(shard.Index, canonical.Count) || shard.Algorithm != shardAlgorithm ||
		shard.Count != canonical.Count || *shard.SourceSHA != *canonical.SourceSHA || *shard.SuiteExpression != *canonical.SuiteExpression {
		return errors.New("shard manifest scope or algorithm does not match canonical evidence")
	}
	index := *shard.Index
	if indices[index] {
		return errors.New("duplicate shard index")
	}
	indices[index] = true
	for _, id := range shard.NodeIDs {
		if !remaining[id] || shardOwner(id, canonical.Count) != index {
			return errors.New("shard contains a duplicate, unexpected, or misowned identity")
		}
		delete(remaining, id)
	}
	return nil
}
