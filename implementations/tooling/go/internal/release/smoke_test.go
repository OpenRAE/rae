package release

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeSmokeReapsChildrenInItsProcessNamespace(t *testing.T) {
	dir := t.TempDir()
	source := `package main
import("bufio";"encoding/json";"fmt";"os";"os/exec";"time")
func main(){
 if len(os.Args)>1 {time.Sleep(10*time.Second);return}
 child:=exec.Command(os.Args[0],"child"); child.Stdout=os.Stdout;child.Stderr=os.Stderr
 if child.Start()!=nil {os.Exit(1)}
 s:=bufio.NewScanner(os.Stdin);for s.Scan(){
 var q struct{ID int;Method string};if json.Unmarshal(s.Bytes(),&q)!=nil{os.Exit(1)}
 var result any;switch q.Method{
 case "initialize":result=map[string]any{"serverInfo":map[string]string{"version":"1"}}
 case "tools/list":result=map[string]any{"tools":[]any{map[string]string{"name":"sdl_overview"}}}
 case "tools/call":result=map[string]any{"content":[]any{map[string]string{"type":"text","text":"{\"processor\":{\"identity\":{\"version\":\"0.1.0\"}}}"}}}
 default:continue}
 b,e:=json.Marshal(map[string]any{"jsonrpc":"2.0","id":q.ID,"result":result});if e!=nil{os.Exit(1)};fmt.Println(string(b))}}
`
	writeFixture(t, filepath.Join(dir, "main.go"), []byte(source))
	binary := filepath.Join(dir, "fixture")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "main.go") // #nosec G204 -- The Go compiler builds this fixed test fixture; no candidate arguments or shell.
	cmd.Dir = dir
	cmd.Env = releaseEnvironment(false)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture build failed: %v, %s", err, output)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := smokeMCP(ctx, binary, "0.1.0"); err != nil {
		t.Fatalf("sandbox did not complete and reap its descendants: %v", err)
	}
}

func TestNativeSmokeAcceptsTheAuthoringServerOfItsReleaseOnly(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "raes-mcp")
	linker := "-X github.com/OpenRAE/rae/implementations/go/internal/base/release.buildVersion=0.1.0"
	cmd := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-ldflags", linker, "-o", binary, "./cmd/raes-mcp") // #nosec G204 -- The Go compiler builds the server of this checkout with fixed arguments.
	cmd.Dir = "../../../../go"
	cmd.Env = releaseEnvironment(false)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("server build failed: %v, %s", err, output)
	}
	if err := smokeMCP(t.Context(), binary, "0.1.0"); err != nil {
		t.Errorf("the server of the release was refused: %v", err)
	}
	if err := smokeMCP(t.Context(), binary, "0.2.0"); failureCode(err) != "release-smoke-version-mismatch" {
		t.Errorf("the server of another release: %v, want a version mismatch", err)
	}
}
