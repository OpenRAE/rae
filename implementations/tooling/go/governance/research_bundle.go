package governance

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const researchBundleMaxBytes = 2 << 20

var researchStableID = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func researchBundleObject(repo *repository, name string) (*mapping, error) {
	data, err := researchBundleData(repo, name)
	if err != nil {
		return nil, err
	}
	return researchBundleValue(data, name)
}

func researchBundleData(repo *repository, name string) ([]byte, error) {
	quoted := pythonRepr(name)
	path, exists := researchRegularPath(repo, name)
	if !exists {
		return nil, policyInputError("missing or unsafe repository artifact " + quoted)
	}
	data, err := researchBytesWithin(repo, path, researchBundleMaxBytes)
	if errors.Is(err, errResearchInputLimit) {
		return nil, policyInputError(fmt.Sprintf("%s exceeds the %d-byte limit", quoted, researchBundleMaxBytes))
	}
	return data, err
}

func researchBundleValue(data []byte, name string) (*mapping, error) {
	quoted := pythonRepr(name)
	text, err := researchUTF8(data)
	if err != nil {
		return nil, policyInputError(quoted + " is not valid UTF-8")
	}
	value, err := decodeJSON([]byte(text), 0, true)
	if err == nil {
		return object(value), nil
	}
	if syntax, ok := errors.AsType[*jsonSyntaxError](err); ok {
		return nil, policyInputError(fmt.Sprintf("%s is not valid JSON (%s at line %d column %d)", quoted, syntax.message, syntax.line, syntax.column))
	}
	if _, ok := errors.AsType[jsonDepthError](err); ok {
		return nil, policyInputError(quoted + " exceeds the JSON decoder depth limit")
	}
	switch err.Error() {
	case researchIntegerLimitMessage:
		return nil, policyInputError(quoted + " contains an integer beyond the digit limit")
	case "JSON source must contain an object":
		return nil, policyInputError(quoted + " must contain a JSON object")
	default:
		return nil, err
	}
}

func researchHasID(value any) bool {
	id, ok := value.(string)
	return ok && researchStableID.MatchString(id)
}

func researchBoundedText(value any, maxRunes int) bool {
	text, ok := value.(string)
	return ok && utf8.RuneCountInString(text) <= maxRunes && strings.TrimFunc(text, pythonWhitespace) != ""
}

func researchBoundedTexts(value any) bool {
	list, ok := value.([]any)
	if !ok || len(list) == 0 || len(list) > 16 {
		return false
	}
	return !slices.ContainsFunc(list, func(item any) bool { return !researchBoundedText(item, 4000) })
}

func researchShape(value any, fields, label string) string {
	record := object(value)
	if record == nil {
		return label + " must be an object"
	}
	if !researchFields(record, fields) {
		return researchFieldsMessage(record, fields, label)
	}
	return ""
}

func researchFields(record *mapping, fields string) bool {
	expected := strings.Fields(fields)
	actual := sortedMappingKeys(record)
	slices.Sort(expected)
	return slices.Equal(actual, expected)
}

func researchFieldsMessage(record *mapping, fields, label string) string {
	expected := strings.Fields(fields)
	slices.Sort(expected)
	return label + " fields must exactly match " + pythonRepr(expected) + researchActualValueSeparator + pythonRepr(sortedMappingKeys(record))
}
