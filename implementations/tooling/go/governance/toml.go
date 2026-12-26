package governance

import (
	"github.com/pelletier/go-toml/v2"
)

func nativeDocumentationIdentity(source []byte) (string, string) {
	var config struct {
		Title  string
		Params struct{ Project string }
	}
	if err := toml.Unmarshal(source, &config); err != nil {
		return "", ""
	}
	return config.Params.Project, config.Title
}
