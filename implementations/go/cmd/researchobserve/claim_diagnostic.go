package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// claimDiagnostic preserves the reference's rendered model error for a
// refused strength rule. It retains only the head and tail of the preview.
func claimDiagnostic(data []byte, message string) string {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var preview claimPreview
	if err := preview.value(decoder); err != nil {
		return message
	}
	return "1 validation error for BehavioralClaimBindingModel\n  Value error, " + message +
		" [type=value_error, input_value=" + preview.text() + ", input_type=dict]\n" +
		"    For further information visit https://errors.pydantic.dev/2.12/v/value_error"
}

type claimPreview struct {
	first [25]rune
	last  [24]rune
	count int
}

func (preview *claimPreview) add(text string) {
	for _, ch := range text {
		if preview.count < len(preview.first) {
			preview.first[preview.count] = ch
		} else {
			preview.last[(preview.count-len(preview.first))%len(preview.last)] = ch
		}
		preview.count++
	}
}

func (preview *claimPreview) text() string {
	if preview.count <= len(preview.first) {
		return string(preview.first[:preview.count])
	}
	start := string(preview.first[:])
	remaining := preview.count - len(preview.first)
	if remaining <= len(preview.last) {
		return start + string(preview.last[:remaining])
	}
	offset := remaining % len(preview.last)
	return start + "..." + string(preview.last[offset:]) + string(preview.last[:offset])
}

func (preview *claimPreview) value(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch value := token.(type) {
	case json.Delim:
		return preview.container(decoder, value)
	case string:
		preview.addQuoted(value)
	case nil:
		preview.add("None")
	case bool:
		if value {
			preview.add("True")
		} else {
			preview.add("False")
		}
	case json.Number:
		preview.add(string(value))
	}
	return nil
}

func (preview *claimPreview) container(decoder *json.Decoder, open json.Delim) error {
	preview.add(string(open))
	for index := 0; decoder.More(); index++ {
		if index != 0 {
			preview.add(", ")
		}
		if err := preview.value(decoder); err != nil {
			return err
		}
		if open == '{' {
			preview.add(": ")
			if err := preview.value(decoder); err != nil {
				return err
			}
		}
	}
	closeToken, err := decoder.Token()
	if closing, ok := closeToken.(json.Delim); ok {
		preview.add(string(closing))
	}
	return err
}

func (preview *claimPreview) addQuoted(value string) {
	quote := "'"
	if strings.Contains(value, "'") && !strings.Contains(value, `"`) {
		quote = `"`
	}
	preview.add(quote)
	for _, ch := range value {
		switch {
		case ch == '\\' || string(ch) == quote:
			preview.add("\\" + string(ch))
		case ch == '\n':
			preview.add(`\n`)
		case ch == '\r':
			preview.add(`\r`)
		case ch == '\t':
			preview.add(`\t`)
		case ch < 32 || ch == 127:
			preview.add(fmt.Sprintf(`\x%02x`, ch))
		default:
			preview.add(string(ch))
		}
	}
	preview.add(quote)
}
