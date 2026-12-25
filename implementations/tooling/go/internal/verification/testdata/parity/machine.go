package parity

// machinePayload mirrors the recorder's projection: it drops free diagnostic
// wording below diagnostics, source_diagnostics and advisories, and keeps
// authored payload values.
func machinePayload(value any, diagnostic bool) any {
	switch typed := value.(type) {
	case []any:
		result := make([]any, len(typed))
		for i, item := range typed {
			result[i] = machinePayload(item, diagnostic)
		}
		return result
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			if diagnostic && (key == "message" || key == "detail" || key == "msg") {
				continue
			}
			if key == "payload" {
				result[key] = item
				continue
			}
			result[key] = machinePayload(item, key == "diagnostics" || key == "source_diagnostics" || key == "advisories")
		}
		return result
	default:
		return value
	}
}
