package parity

import (
	"encoding/json"
	"os"
)

// The agent guidance names its sources. The corpus recorded the names of
// sources that the Go cutover replaced.
func namesRetiredSources(c Case) bool {
	return c.Key() == "mcp raes_agent_guidance"
}

func retiredNames() (map[string]string, error) {
	var names map[string]string
	err := decodeFile(os.DirFS("."), "retired-names.json", &names)
	return names, err
}

// currentNames replaces each complete recorded string that the closed table
// names. All other content compares as it was recorded.
func currentNames(raw json.RawMessage) (json.RawMessage, error) {
	names, err := retiredNames()
	if err != nil {
		return nil, err
	}
	value, err := decodeResult(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(replaceNames(value, names))
}

func replaceNames(value any, names map[string]string) any {
	switch value := value.(type) {
	case string:
		if current, ok := names[value]; ok {
			return current
		}
	case []any:
		for i, item := range value {
			value[i] = replaceNames(item, names)
		}
	case map[string]any:
		for key, item := range value {
			value[key] = replaceNames(item, names)
		}
	}
	return value
}
