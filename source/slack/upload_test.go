package slack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeUploads mimics Slack's external upload flow: it hands out upload URLs,
// rejects a body that differs from the announced length, and only shares files
// whose bytes arrived.
type fakeUploads struct {
	t         *testing.T
	failName  string
	announced map[string]int
	names     map[string]string
	received  map[string]string
	shared    map[string]string
	completes int
}

func (f *fakeUploads) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/files.getUploadURLExternal":
		id := "F" + strconv.Itoa(len(f.names)+1)
		f.announced[id], _ = strconv.Atoi(r.FormValue("length"))
		f.names[id] = r.FormValue("filename")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "upload_url": "http://" + r.Host + "/upload/" + id, "file_id": id})
	case strings.HasPrefix(r.URL.Path, "/upload/"):
		id := strings.TrimPrefix(r.URL.Path, "/upload/")
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			f.t.Error("credentials sent to the upload URL")
		}
		if f.names[id] == f.failName || len(body) != f.announced[id] {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		f.received[id] = string(body)
	case r.URL.Path == "/files.completeUploadExternal":
		f.completes++
		var files []File
		if err := json.Unmarshal([]byte(r.FormValue("files")), &files); err != nil {
			f.t.Errorf("files param: %v", err)
		}
		for i := range files {
			if _, ok := f.received[files[i].ID]; !ok {
				f.t.Errorf("file %s shared before its bytes arrived", files[i].ID)
			}
			files[i].Name = f.names[files[i].ID]
		}
		for _, key := range []string{"channel_id", "initial_comment", "thread_ts"} {
			f.shared[key] = r.FormValue(key)
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "files": files})
	default:
		f.t.Errorf("unexpected call %s", r.URL.Path)
	}
}

func newFakeUploads(t *testing.T) *fakeUploads {
	return &fakeUploads{t: t, announced: map[string]int{}, names: map[string]string{}, received: map[string]string{}, shared: map[string]string{}}
}

func writeUpload(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClient_UploadFiles_SharesAllFilesInOneThreadMessage(t *testing.T) {
	fake := newFakeUploads(t)
	c := testBrowserServer(t, fake.ServeHTTP)
	log := "=== RUN TestPairing\n--- FAIL: device offline\n"
	png := "\x89PNG\r\n\x1a\n\x00\xff\x00binary"

	files, err := c.UploadFiles(context.Background(), "D02ALICE", "2 failures & a *screenshot*", "1785334150.236249",
		[]string{writeUpload(t, "device-test.log", log), writeUpload(t, "screen shot.png", png)})
	if err != nil {
		t.Fatal(err)
	}

	if fake.received["F1"] != log || fake.received["F2"] != png {
		t.Errorf("uploaded bytes differ: %q", fake.received)
	}
	if fake.completes != 1 {
		t.Errorf("shared in %d messages, want 1", fake.completes)
	}
	if fake.shared["channel_id"] != "D02ALICE" || fake.shared["thread_ts"] != "1785334150.236249" || fake.shared["initial_comment"] != "2 failures & a *screenshot*" {
		t.Errorf("shared with %v", fake.shared)
	}
	if len(files) != 2 || files[0].Name != "device-test.log" || files[1].Name != "screen shot.png" {
		t.Errorf("files = %+v", files)
	}
}

func TestClient_UploadFiles_SharesNothingWhenOneUploadFails(t *testing.T) {
	fake := newFakeUploads(t)
	fake.failName = "trace.log"
	c := testServer(t, fake.ServeHTTP)

	_, err := c.UploadFiles(context.Background(), "C01SUPPORT", "logs", "",
		[]string{writeUpload(t, "device-test.log", "ok"), writeUpload(t, "trace.log", "lost")})
	if err == nil || !strings.Contains(err.Error(), "trace.log") {
		t.Errorf("error = %v, want it to name trace.log", err)
	}
	if fake.completes != 0 {
		t.Error("a partial set of files was shared")
	}
}

func TestClient_ResolveDestination(t *testing.T) {
	var opened string
	c := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/conversations.open":
			opened = r.FormValue("users")
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "channel": map[string]any{"id": "D-" + opened}})
		case "/users.list":
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "members": []map[string]any{
				{"id": "U01ALICE", "name": "general", "profile": map[string]any{"real_name": "Alice Rao", "email": "alice@acme.com"}},
			}})
		case "/conversations.list":
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "channels": []map[string]any{{"id": "C01GENERAL", "name": "general"}}})
		}
	})

	for ref, want := range map[string]string{
		"general":        "C01GENERAL",
		"#general":       "C01GENERAL",
		"D09EXISTING":    "D09EXISTING",
		"@general":       "D-U01ALICE",
		"@Alice Rao":     "D-U01ALICE",
		"alice@acme.com": "D-U01ALICE",
		"U01ALICE":       "D-U01ALICE",
	} {
		opened = ""
		got, err := c.ResolveDestination(context.Background(), ref)
		if err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", ref, got, err, want)
		}
		if !strings.HasPrefix(want, "D-") && opened != "" {
			t.Errorf("%q opened a DM with %s", ref, opened)
		}
	}
}
