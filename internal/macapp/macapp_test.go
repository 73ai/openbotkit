package macapp

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

type entry struct {
	name     string
	body     string
	mode     int64
	typeflag byte
	link     string
}

func buildArchive(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		typeflag := e.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		hdr := &tar.Header{Name: e.name, Mode: e.mode, Typeflag: typeflag, Linkname: e.link}
		if typeflag == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func signedApp(version string) []entry {
	return []entry{
		{name: "OpenBotKit.app/", mode: 0o755, typeflag: tar.TypeDir},
		{name: "OpenBotKit.app/Contents/", mode: 0o755, typeflag: tar.TypeDir},
		{name: "OpenBotKit.app/Contents/MacOS/", mode: 0o755, typeflag: tar.TypeDir},
		{name: "OpenBotKit.app/Contents/MacOS/openbotkit", body: "binary " + version, mode: 0o755},
		{name: "OpenBotKit.app/Contents/Info.plist", body: "plist", mode: 0o644},
		{name: "OpenBotKit.app/Contents/_CodeSignature/CodeResources", body: "seal " + version, mode: 0o644},
		{name: "OpenBotKit.app/Contents/CodeResources", body: "ticket " + version, mode: 0o644},
	}
}

func useHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return filepath.Join(home, "Applications")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestInstallFreshAndReplace(t *testing.T) {
	apps := useHome(t)
	if _, ok := Executable(); ok {
		t.Fatal("Executable reports an app before install")
	}

	if err := Install(buildArchive(t, signedApp("1"))); err != nil {
		t.Fatalf("fresh install: %v", err)
	}
	exe, ok := Executable()
	if !ok || exe != filepath.Join(apps, "OpenBotKit.app", "Contents", "MacOS", "openbotkit") {
		t.Fatalf("Executable = %q, %v", exe, ok)
	}
	info, _ := os.Stat(exe)
	if info.Mode().Perm()&0o100 == 0 {
		t.Errorf("app executable lost its execute bit: %v", info.Mode())
	}
	if got := readFile(t, filepath.Join(apps, "OpenBotKit.app", "Contents", "CodeResources")); got != "ticket 1" {
		t.Errorf("stapled ticket = %q", got)
	}

	next := append(signedApp("2")[:6], entry{name: "OpenBotKit.app/Contents/Resources/new.txt", body: "n", mode: 0o644})
	if err := Install(buildArchive(t, next)); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if got := readFile(t, exe); got != "binary 2" {
		t.Errorf("executable after replace = %q", got)
	}
	if _, err := os.Stat(filepath.Join(apps, "OpenBotKit.app", "Contents", "CodeResources")); !os.IsNotExist(err) {
		t.Errorf("file from the old bundle survived the replace: %v", err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(apps, "OpenBotKit.app.*"))
	if len(leftovers) != 0 {
		t.Errorf("leftover staging directories: %v", leftovers)
	}
}

func TestInstallRejectsBadArchivesAndKeepsInstalledApp(t *testing.T) {
	apps := useHome(t)
	if err := Install(buildArchive(t, signedApp("1"))); err != nil {
		t.Fatal(err)
	}
	exe, _ := Executable()

	bad := map[string][]entry{
		"escape through dotdot": append(signedApp("2"), entry{name: "OpenBotKit.app/../../escaped", body: "x", mode: 0o644}),
		"outside the bundle":    append(signedApp("2"), entry{name: "other/file", body: "x", mode: 0o644}),
		"absolute path":         append(signedApp("2"), entry{name: "/tmp/escaped", body: "x", mode: 0o644}),
		"symlink":               append(signedApp("2"), entry{name: "OpenBotKit.app/Contents/link", typeflag: tar.TypeSymlink, link: "/etc/passwd"}),
		"no executable":         signedApp("2")[:3],
		"not executable": {
			{name: "OpenBotKit.app/Contents/MacOS/openbotkit", body: "binary 2", mode: 0o644},
		},
	}
	for name, entries := range bad {
		t.Run(name, func(t *testing.T) {
			if err := Install(buildArchive(t, entries)); err == nil {
				t.Fatal("Install accepted a bad archive")
			}
			if got := readFile(t, exe); got != "binary 1" {
				t.Errorf("installed app changed to %q", got)
			}
			if _, err := os.Stat(filepath.Join(apps, "OpenBotKit.app.new")); !os.IsNotExist(err) {
				t.Errorf("staging directory left behind: %v", err)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(apps), "escaped")); !os.IsNotExist(err) {
		t.Errorf("archive wrote outside the bundle: %v", err)
	}
}

func TestInstallRejectsCorruptArchive(t *testing.T) {
	useHome(t)
	if err := Install([]byte("not a gzip stream")); err == nil {
		t.Fatal("Install accepted garbage")
	}
	if _, ok := Executable(); ok {
		t.Fatal("garbage created an app")
	}
}
