package governance

import (
	"regexp"
	"strconv"
	"unicode/utf16"
)

const errSchemaPattern = policyInputError("schema pattern is outside the supported standard-library profile")

// schemaSpelling finds each escape pair and each strict end. A pair is one
// token, so an escaped backslash or dollar cannot start a spelling.
var schemaSpelling = regexp.MustCompile(`(?s)\\u[0-9A-Fa-f]{4}|\\.|\$\(\?!\[\\s\\S\]\)`)

// compileSchemaPattern compiles Go syntax and the two spellings that the
// published schemas need: a strict end and a four-digit Unicode escape.
func compileSchemaPattern(source string) (*regexp.Regexp, error) {
	pattern, err := regexp.Compile(schemaSpelling.ReplaceAllStringFunc(source, goSpelling))
	if err != nil {
		return nil, errSchemaPattern
	}
	return pattern, nil
}

// goSpelling returns the Go form of one match. A surrogate keeps its original
// form, which Go refuses, because one Go character cannot match half a pair.
func goSpelling(spelling string) string {
	if spelling == `$(?![\s\S])` {
		return `\z`
	}
	if len(spelling) != len(`\u0000`) {
		return spelling
	}
	digits := spelling[2:]
	if value, err := strconv.ParseUint(digits, 16, 16); err != nil || utf16.IsSurrogate(rune(value)) {
		return spelling
	}
	return `\x{` + digits + `}`
}
