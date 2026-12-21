//go:build !windows

package obkmacos

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNotesStillReadThroughHelperFromBeforeTheIndex(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(BinaryPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	helper := `#!/bin/sh
if [ "$1" = notes ]; then
  echo '{"notes":[{"id":"n1","title":"Rent","body":"due on the 5th","modifiedAt":"2026-12-20T09:30:00Z"}],"folders":[]}'
  exit 0
fi
echo "{\"error\":\"Unknown command: $1. Use: contacts, notes, check\",\"code\":\"usage\"}"
exit 1
`
	if err := os.WriteFile(BinaryPath(), []byte(helper), 0o755); err != nil {
		t.Fatal(err)
	}
	index, err := FetchNotesIndex()
	if err != nil || len(index.Notes) != 1 || index.Notes[0].ID != "n1" {
		t.Fatalf("index = %+v, %v", index, err)
	}
	bodies, err := FetchNoteBodies([]string{"n1"})
	if err != nil || bodies["n1"] != "due on the 5th" {
		t.Fatalf("bodies = %v, %v", bodies, err)
	}
}
