package slack

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func runSend(t *testing.T, args ...string) error {
	t.Helper()
	t.Setenv("OBK_CONFIG_DIR", t.TempDir())
	sendCmd.Flags().Set("to", "")
	sendCmd.Flags().Set("text", "")
	sendCmd.Flags().Lookup("file").Value.(pflag.SliceValue).Replace(nil)
	Cmd.SetOut(io.Discard)
	Cmd.SetErr(io.Discard)
	Cmd.SetArgs(append([]string{"send"}, args...))
	t.Cleanup(func() { Cmd.SetArgs(nil) })
	return Cmd.Execute()
}

func TestSendCmd_ValidatesBeforeLoadingCredentials(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.log")
	full := filepath.Join(dir, "device-test.log")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("--- FAIL: device offline\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		args []string
		want string
	}{
		"no recipient":            {[]string{"--text", "hi"}, "--to"},
		"no content":              {[]string{"--to", "@alice"}, "empty message"},
		"missing file":            {[]string{"--to", "@alice", "--file", full, "--file", filepath.Join(dir, "gone.log")}, "gone.log"},
		"empty file":              {[]string{"--to", "@alice", "--file", empty}, "file is empty"},
		"directory":               {[]string{"--to", "@alice", "--file", dir}, "not a regular file"},
		"file without text is ok": {[]string{"--to", "@alice", "--file", full}, "no Slack workspace configured"},
	} {
		t.Run(name, func(t *testing.T) {
			err := runSend(t, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}
