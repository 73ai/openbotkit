package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func installApp(t *testing.T, home string) string {
	t.Helper()
	exe := filepath.Join(home, "Applications", "OpenBotKit.app", "Contents", "MacOS", "openbotkit")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("signed"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func testConfig(home string) *ServiceConfig {
	return &ServiceConfig{
		Name:       "daemon",
		BinaryPath: filepath.Join(home, ".local", "bin", "obk"),
		Args:       []string{"service", "run", "daemon"},
		LogPath:    filepath.Join(home, ".obk", "daemon.log"),
		Env:        map[string]string{"HOME": home, "PATH": "/usr/bin:/a&b"},
	}
}

func TestLaunchdJobRunsFromSignedAppWithoutWrapper(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	app := installApp(t, home)
	m := &launchdManager{name: "daemon"}

	path, err := m.writeJob(testConfig(home))
	if err != nil {
		t.Fatalf("writeJob: %v", err)
	}
	plist, _ := os.ReadFile(path)
	got := string(plist)

	wantArgs := "\t\t<string>" + app + "</string>\n\t\t<string>service</string>\n\t\t<string>run</string>\n\t\t<string>daemon</string>"
	if !strings.Contains(got, "<key>ProgramArguments</key>\n\t<array>\n"+wantArgs+"\n\t</array>") {
		t.Errorf("ProgramArguments is not the app executable plus args:\n%s", got)
	}
	for _, banned := range []string{"/bin/sh", "openbotkit-daemon", ".local/bin/obk"} {
		if strings.Contains(got, banned) {
			t.Errorf("plist mentions %q:\n%s", banned, got)
		}
	}
	if !strings.Contains(got, "<key>WatchPaths</key>\n\t<array>\n\t\t<string>"+app+"</string>") {
		t.Errorf("WatchPaths does not watch the app executable:\n%s", got)
	}
	if !strings.Contains(got, "/usr/bin:/a&amp;b") {
		t.Errorf("environment value is not XML escaped:\n%s", got)
	}
	if strings.Index(got, "<key>HOME</key>") > strings.Index(got, "<key>PATH</key>") {
		t.Errorf("environment is not sorted:\n%s", got)
	}
	if !strings.HasSuffix(path, filepath.Join("Library", "LaunchAgents", "com.openbotkit.obk.daemon.plist")) {
		t.Errorf("plist path = %s", path)
	}
}

func TestLaunchdJobMigratesWrapperInstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := testConfig(home)
	m := &launchdManager{name: "daemon"}

	wrapper, _ := m.legacyWrapperPath()
	os.MkdirAll(filepath.Dir(wrapper), 0o700)
	os.WriteFile(wrapper, []byte("#!/bin/sh\nexec '"+cfg.BinaryPath+"' 'service' 'run' 'daemon'\n"), 0o755)
	otherWrapper := filepath.Join(filepath.Dir(wrapper), "openbotkit-server")
	os.WriteFile(otherWrapper, []byte("#!/bin/sh\n"), 0o755)

	app := installApp(t, home)
	path, err := m.writeJob(cfg)
	if err != nil {
		t.Fatalf("writeJob: %v", err)
	}
	plist, _ := os.ReadFile(path)
	if !strings.Contains(string(plist), "<string>"+app+"</string>") || strings.Contains(string(plist), wrapper) {
		t.Errorf("plist still points at the wrapper:\n%s", plist)
	}
	if _, err := os.Stat(wrapper); !os.IsNotExist(err) {
		t.Errorf("wrapper for this job survived: %v", err)
	}
	if _, err := os.Stat(otherWrapper); err != nil {
		t.Errorf("wrapper of the other job was removed: %v", err)
	}
}

func TestLaunchdJobFallsBackToBinaryWhenAppIsMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := testConfig(home)
	m := &launchdManager{name: "server"}

	path, err := m.writeJob(cfg)
	if err != nil {
		t.Fatalf("writeJob: %v", err)
	}
	plist, _ := os.ReadFile(path)
	if !strings.Contains(string(plist), "<array>\n\t\t<string>"+cfg.BinaryPath+"</string>\n\t\t<string>service</string>") {
		t.Errorf("plist does not run the binary directly:\n%s", plist)
	}
	if strings.Contains(string(plist), "/bin/sh") {
		t.Errorf("plist uses a shell:\n%s", plist)
	}
	if wrapper, _ := m.legacyWrapperPath(); fileExists(wrapper) {
		t.Errorf("a wrapper was written: %s", wrapper)
	}
}
