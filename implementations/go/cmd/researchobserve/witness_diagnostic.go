package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func witnessDiagnostic(contract string, document []byte, err error) string {
	var value any
	_ = json.Unmarshal(document, &value)
	pointers := validation.InstancePointers(err)
	if len(pointers) == 0 {
		pointers = []string{""}
	}
	issues := make([]string, 0, min(5, len(pointers)))
	undeclared := validation.UndeclaredPointers(err)
	identifier := validation.IdentifierPointers(err)
	for _, pointer := range pointers[:cap(issues)] {
		segments := witnessPointer(pointer)
		kind := witnessFailureType(value, segments, slices.Contains(undeclared, pointer), slices.Contains(identifier, pointer))
		issues = append(issues, witnessLocation(segments, kind)+" ("+kind+")")
	}
	remainder := ""
	if len(pointers) > len(issues) {
		remainder = fmt.Sprintf(", and %d more", len(pointers)-len(issues))
	}
	return fmt.Sprintf("%s failed contract validation: failed closed-world validation (%d error(s)): %s%s",
		contract, len(pointers), strings.Join(issues, ", "), remainder)
}

func witnessFailureType(value any, segments []string, extra, identifier bool) string {
	switch {
	case extra:
		return "extra_forbidden"
	case identifier:
		return "string_pattern_mismatch"
	case !witnessPresent(value, segments):
		return "missing"
	default:
		return "value_error"
	}
}

func witnessPointer(pointer string) []string {
	if pointer == "" {
		return nil
	}
	segments := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	unescape := strings.NewReplacer("~1", "/", "~0", "~")
	for i, segment := range segments {
		segments[i] = unescape.Replace(segment)
	}
	return segments
}

func witnessPresent(value any, segments []string) bool {
	for _, segment := range segments {
		switch container := value.(type) {
		case map[string]any:
			var found bool
			value, found = container[segment]
			if !found {
				return false
			}
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(container) {
				return false
			}
			value = container[index]
		default:
			return false
		}
	}
	return true
}

func witnessLocation(segments []string, kind string) string {
	if len(segments) == 0 {
		return "<root>"
	}
	safe := regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	location := make([]string, len(segments))
	for i, segment := range segments {
		numeric := segment != "" && strings.Trim(segment, "0123456789") == ""
		if numeric || kind != "extra_forbidden" && safe.MatchString(segment) {
			location[i] = segment
		} else {
			location[i] = "<field>"
		}
	}
	return strings.Join(location, ".")
}
