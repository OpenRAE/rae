package researchcapture

// RecordedSourceValid checks the recorded source identity's bounded shape.
// It neither reads current sources nor renews a historical observation.
func RecordedSourceValid(data []byte) bool {
	state, err := decodeDocument(data, documentLimit)
	if err != nil {
		return false
	}
	if state[profileField] == goProfile {
		return validGoSourceState(state) && digestPattern.MatchString(text(state["implementation_digest"])) &&
			len(values(state["sources"])) > 0 && len(values(state["sources"])) <= sourceCount
	}
	return hasKeys(state, profileField, "base_revision", "checkout_state", "implementation_digest") &&
		(state[profileField] == pythonProfile || state[profileField] == "python-reference-source/v1") &&
		commitPattern.MatchString(text(state["base_revision"])) &&
		digestPattern.MatchString(text(state["implementation_digest"])) &&
		(state["checkout_state"] == checkoutClean || state["checkout_state"] == checkoutModified)
}
