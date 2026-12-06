package conformance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// a reference that did not run a chunk to its end has not said the chunk fails. each way it
// can stop short is told apart from an answer, and named.
func TestAReferenceThatGaveNoAnswerIsNotAnError(test *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		test.Skip("no /bin/sh")
	}
	directory := test.TempDir()
	stand := func(name, script string) string {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			test.Fatal(err)
		}
		return path
	}
	for name, example := range map[string]struct {
		script, output, failure string
	}{
		"answers":      {script: "echo integer:1", output: "integer:1\n"},
		"says no":      {script: "echo refused; exit 1", output: Failure},
		"is killed":    {script: "echo half; kill -9 $$", failure: "was stopped"},
		"hangs":        {script: "exec sleep 30", failure: "did not finish within"},
		"is not there": {failure: "could not be run"},
	} {
		executable := filepath.Join(directory, "missing")
		if example.script != "" {
			executable = stand(strings.ReplaceAll(name, " ", "-"), example.script)
		}
		output, err := referenceAnswer(executable, "return 1", test.TempDir(), 300*time.Millisecond)
		switch {
		case example.failure == "" && (err != nil || output != example.output):
			test.Errorf("a reference that %s: %q, %v", name, output, err)
		case example.failure != "" && (err == nil || !strings.Contains(err.Error(), example.failure)):
			test.Errorf("a reference that %s: %q, %v", name, output, err)
		}
	}
}
