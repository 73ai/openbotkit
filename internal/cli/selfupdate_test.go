package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/73ai/openbotkit/internal/macapp"
)

func buildArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestReleaseAssetNamesMatchGoreleaser(t *testing.T) {
	if got := releaseAssetName("v0.16.0", "darwin", "arm64"); got != "openbotkit_0.16.0_darwin_arm64.tar.gz" {
		t.Errorf("asset = %q", got)
	}
	if got := checksumsAssetName("v0.16.0"); got != "openbotkit_0.16.0_checksums.txt" {
		t.Errorf("checksums = %q", got)
	}
}

func TestVerifyChecksum(t *testing.T) {
	archive := buildArchive(t, map[string]string{"obk": "new binary"})
	sum := sha256.Sum256(archive)
	name := "openbotkit_0.16.0_darwin_arm64.tar.gz"
	checksums := []byte("deadbeef  openbotkit_0.16.0_linux_amd64.tar.gz\n" + hex.EncodeToString(sum[:]) + "  " + name + "\n")

	if err := verifyChecksum(archive, name, checksums); err != nil {
		t.Fatalf("valid archive rejected: %v", err)
	}
	tampered := append([]byte{}, archive...)
	tampered[len(tampered)-1] ^= 0xff
	if err := verifyChecksum(tampered, name, checksums); err == nil {
		t.Fatal("tampered archive accepted")
	}
	if err := verifyChecksum(archive, "openbotkit_0.16.0_linux_arm64.tar.gz", checksums); err == nil {
		t.Fatal("archive without a listed checksum accepted")
	}
}

func TestExtractBinaryAndReplaceThroughSymlink(t *testing.T) {
	archive := buildArchive(t, map[string]string{"README.md": "docs", "obk": "new binary"})
	bin, err := extractBinary(archive, "obk")
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "obk")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "openbotkit")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}

	if err := replaceBinary(resolved, bin); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(link)
	if string(got) != "new binary" {
		t.Errorf("binary via symlink = %q", got)
	}
	info, _ := os.Lstat(target)
	if info.Mode().Perm() != 0o755 || !info.Mode().IsRegular() {
		t.Errorf("target mode = %v", info.Mode())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("leftover temp files: %v", entries)
	}
}

func TestNixManaged(t *testing.T) {
	cases := map[string]bool{
		"/nix/store/9w3k2l1q-openbotkit-0.16.0/bin/obk": true,
		"/Users/me/.local/bin/obk":                      false,
		"/home/me/.local/bin/obk":                       false,
		"/nix/storefront/bin/obk":                       false,
		"/opt/nix/store/abc-openbotkit/bin/obk":         false,
	}
	for path, want := range cases {
		if got := nixManaged(path); got != want {
			t.Errorf("nixManaged(%q) = %v, want %v", path, got, want)
		}
	}
}

func serveRelease(t *testing.T, tag string, files map[string][]byte) *int {
	t.Helper()
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		body, ok := files[strings.TrimPrefix(r.URL.Path, "/"+tag+"/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	old := downloadBase
	downloadBase = srv.URL + "/"
	t.Cleanup(func() { downloadBase = old })
	return &requests
}

func appArchive(t *testing.T, version string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name, body string
		mode       int64
	}{
		{"OpenBotKit.app/Contents/MacOS/openbotkit", "binary " + version, 0o755},
		{"OpenBotKit.app/Contents/Info.plist", "plist", 0o644},
		{"OpenBotKit.app/Contents/CodeResources", "ticket " + version, 0o644},
	} {
		tw.WriteHeader(&tar.Header{Name: f.name, Mode: f.mode, Size: int64(len(f.body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(f.body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func checksumLine(data []byte, name string) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) + "  " + name + "\n"
}

func TestMacAppAssetName(t *testing.T) {
	if got := macAppAssetName("v0.19.0", "arm64"); got != "openbotkit-app_0.19.0_darwin_arm64.tar.gz" {
		t.Errorf("asset = %q", got)
	}
}

func TestInstallMacApp(t *testing.T) {
	const tag = "v0.19.0"
	asset := macAppAssetName(tag, runtime.GOARCH)
	archive := appArchive(t, "0.19.0")
	checksums := checksumsAssetName(tag)

	t.Run("installs a verified app", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		serveRelease(t, tag, map[string][]byte{
			asset:     archive,
			checksums: []byte(checksumLine(archive, asset)),
		})
		installed, err := installMacApp(tag)
		if err != nil || !installed {
			t.Fatalf("installMacApp = %v, %v", installed, err)
		}
		exe, ok := macapp.Executable()
		if !ok {
			t.Fatal("app executable missing after install")
		}
		if got, _ := os.ReadFile(exe); string(got) != "binary 0.19.0" {
			t.Errorf("executable = %q", got)
		}
	})

	t.Run("a release without an app asset is not an error", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		serveRelease(t, tag, map[string][]byte{checksums: []byte("deadbeef  openbotkit_0.19.0_linux_amd64.tar.gz\n")})
		installed, err := installMacApp(tag)
		if err != nil || installed {
			t.Fatalf("installMacApp = %v, %v, want false and no error", installed, err)
		}
		if _, ok := macapp.Executable(); ok {
			t.Error("an app appeared without an asset")
		}
	})

	t.Run("a tampered app is rejected and the installed app stays", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		if err := macapp.Install(appArchive(t, "0.18.0")); err != nil {
			t.Fatal(err)
		}
		tampered := appArchive(t, "evil")
		serveRelease(t, tag, map[string][]byte{
			asset:     tampered,
			checksums: []byte(checksumLine(archive, asset)),
		})
		installed, err := installMacApp(tag)
		if err == nil || installed {
			t.Fatalf("installMacApp = %v, %v, want a checksum error", installed, err)
		}
		exe, _ := macapp.Executable()
		if got, _ := os.ReadFile(exe); string(got) != "binary 0.18.0" {
			t.Errorf("installed app changed to %q", got)
		}
	})

	t.Run("an app missing from the checksums is rejected", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		serveRelease(t, tag, map[string][]byte{
			asset:     archive,
			checksums: []byte("deadbeef  openbotkit_0.19.0_linux_amd64.tar.gz\n"),
		})
		if installed, err := installMacApp(tag); err == nil || installed {
			t.Fatalf("installMacApp = %v, %v, want an error", installed, err)
		}
	})
}

func TestRefreshMacAppKeepsCurrentAppWithoutDownloading(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the app is installed on macOS only")
	}
	t.Setenv("HOME", t.TempDir())
	if err := macapp.Install(appArchive(t, "0.19.0")); err != nil {
		t.Fatal(err)
	}
	requests := serveRelease(t, "v0.19.0", nil)
	installed, err := refreshMacApp("v0.19.0", false)
	if err != nil || installed {
		t.Fatalf("refreshMacApp = %v, %v", installed, err)
	}
	if *requests != 0 {
		t.Errorf("made %d requests for an app that is already installed", *requests)
	}
}
