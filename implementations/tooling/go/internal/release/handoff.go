package release

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
)

func writeHandoff(destination string, assets []asset) error {
	if len(assets) == 0 {
		return refuse("admission-publication-output-unsafe")
	}
	for _, record := range assets {
		if !validAsset(record) {
			return refuse("admission-publication-output-unsafe")
		}
	}
	root, err := openDirectory(filepath.Dir(destination))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(destination)
	if !safeName(name) {
		return refuse("admission-publication-output-unsafe")
	}
	data, err := json.Marshal(assets)
	if err != nil {
		return err
	}
	stage := ".release-handoff-" + rand.Text()
	file, err := root.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return refuse("release-output-unavailable")
	}
	defer func() { _ = file.Close(); _ = root.Remove(stage) }()
	if _, checkErr := file.Write(append(append([]byte("assets="), data...), '\n')); checkErr != nil {
		return refuse("release-output-unavailable")
	}
	if checkErr := file.Sync(); checkErr != nil {
		return refuse("release-output-unavailable")
	}
	if checkErr := file.Close(); checkErr != nil {
		return refuse("release-output-unavailable")
	}
	if checkErr := root.Link(stage, name); checkErr != nil {
		return refuse("release-output-unavailable")
	}
	dir, err := root.Open(".")
	if err != nil {
		_ = root.Remove(name)
		return refuse("release-output-unavailable")
	}
	defer func() { _ = dir.Close() }()
	if checkErr := dir.Sync(); checkErr != nil {
		_ = root.Remove(name)
		return refuse("release-output-unavailable")
	}
	return nil
}
