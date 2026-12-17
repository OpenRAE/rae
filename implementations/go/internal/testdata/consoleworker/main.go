// The corpus worker reuses the production root dispatcher and its immutable
// schema owners. It is a test fixture, not an installed command.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
	"github.com/OpenRAE/rae/implementations/go/runtime/command"
	"github.com/OpenRAE/rae/implementations/go/runtime/release"
)

type request struct {
	Dir   string   `json:"dir"`
	Args  []string `json:"args"`
	Stdin []byte   `json:"stdin"`
}

type response struct {
	Code    int    `json:"code"`
	Stdout  []byte `json:"stdout"`
	PID     int    `json:"pid"`
	Failure string `json:"failure"`
}

func main() { os.Exit(serve()) }

func serve() int {
	decoder, encoder := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var input request
		if err := decoder.Decode(&input); err != nil {
			if err == io.EOF {
				return 0
			}
			return 1
		}
		result := invoke(input)
		if err := encoder.Encode(result); err != nil {
			return 1
		}
	}
}

func invoke(input request) response {
	result := response{PID: os.Getpid()}
	if err := os.Chdir(input.Dir); err != nil {
		result.Failure = "console working directory is unavailable"
		return result
	}
	var output bytes.Buffer
	result.Code = command.Run(context.Background(), input.Args, authoring.Streams{In: bytes.NewReader(input.Stdin), Out: &output, Err: io.Discard}, release.Version())
	result.Stdout = output.Bytes()
	return result
}
