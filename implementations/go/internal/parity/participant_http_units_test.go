package parity

import (
	"testing"
)

func TestParticipantHTTPBodyChunksCoverTheBodyFile(t *testing.T) {
	files := map[string][]byte{"body.json": []byte("abcdef")}
	valid := participantHTTPRequest{BodyFile: "body.json", ChunkSizes: []int{2, 4}}
	if body, err := valid.requestBody(files); err != nil || string(body) != "abcdef" {
		t.Fatalf("body = %q, %v", body, err)
	}
	for name, request := range map[string]participantHTTPRequest{
		"missing file":   {BodyFile: "absent.json"},
		"negative chunk": {BodyFile: "body.json", ChunkSizes: []int{-1}},
		"long chunk":     {BodyFile: "body.json", ChunkSizes: []int{7}},
		"short chunks":   {BodyFile: "body.json", ChunkSizes: []int{2}},
	} {
		if _, err := request.requestBody(files); err == nil {
			t.Fatalf("%s: the body was read", name)
		}
	}
}
