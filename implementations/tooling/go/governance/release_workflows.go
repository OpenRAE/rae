package governance

import (
	"errors"
	"slices"
	"strings"
)

// ReleaseWorkflowActions inventories immutable actions in a release workflow
// and its local reusable calls, using the existing closed workflow reader.
func ReleaseWorkflowActions(root, entrypoint string) ([]map[string]string, error) {
	r, err := openRepository(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.root.Close() }()
	pending := []string{entrypoint}
	visited := map[string]bool{}
	actions := map[string]string{}
	for len(pending) > 0 {
		name := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if visited[name] {
			continue
		}
		visited[name] = true
		next, scanErr := releaseActionReferences(r, name, actions)
		if scanErr != nil {
			return nil, scanErr
		}
		pending = append(pending, next...)
	}
	keys := []string{}
	for key := range actions {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	result := make([]map[string]string, 0, len(keys))
	for _, key := range keys {
		action, commit, _ := strings.Cut(key, "@")
		result = append(result, map[string]string{"action": action, "commit": commit})
	}
	return result, nil
}

func releaseActionReferences(r *repository, name string, actions map[string]string) ([]string, error) {
	pending := []string{}
	if !repositoryPath(name) || !strings.HasPrefix(name, ".github/workflows/") {
		return nil, errors.New("release workflow cannot be read safely")
	}
	workflows, _, findings := workflowDocuments(r, []string{name})
	if len(findings) > 0 || workflows[name] == nil {
		return nil, errors.New("release workflow cannot be read safely")
	}
	for _, reference := range releaseUses(workflows[name]) {
		if strings.HasPrefix(reference, "./.github/workflows/") {
			pending = append(pending, reference[2:])
			continue
		}
		if !actionPinPattern.MatchString(reference) {
			return nil, errors.New("release action must use a commit pin")
		}
		action, commit, _ := strings.Cut(reference, "@")
		actions[action+"@"+commit] = commit
	}
	return pending, nil
}

func releaseUses(workflow *mapping) []string {
	uses := []string{}
	jobs := object(workflow.get("jobs"))
	if jobs == nil {
		return uses
	}
	for _, key := range jobs.keys {
		job := object(jobs.get(key))
		if job == nil {
			continue
		}
		entries := append([]any{job}, toolingList(job.get("steps"))...)
		for _, entry := range entries {
			if value := object(entry); value != nil {
				if ref, ok := value.get("uses").(string); ok {
					uses = append(uses, ref)
				}
			}
		}
	}
	return uses
}
