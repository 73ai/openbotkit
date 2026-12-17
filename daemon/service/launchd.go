package service

import (
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/73ai/openbotkit/internal/macapp"
)

const plistTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
%s
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>WatchPaths</key>
	<array>
		<string>%s</string>
	</array>
%s
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>`

type launchdManager struct {
	name string
}

func (m *launchdManager) label() string {
	return "com.openbotkit.obk." + m.name
}

func (m *launchdManager) plistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir: %w", err)
	}
	return filepath.Join(home, "Library", "LaunchAgents", m.label()+".plist"), nil
}

func (m *launchdManager) legacyWrapperPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir: %w", err)
	}
	return filepath.Join(home, ".obk", "bin", "openbotkit-"+m.name), nil
}

func LegacyWrapperInstalled(name string) bool {
	path, err := (&launchdManager{name: name}).legacyWrapperPath()
	return err == nil && fileExists(path)
}

func xmlEscape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

func renderPlist(label string, programArgs []string, logPath string, env map[string]string) string {
	var args []string
	for _, a := range programArgs {
		args = append(args, fmt.Sprintf("\t\t<string>%s</string>", xmlEscape(a)))
	}

	var envXML string
	if len(env) > 0 {
		keys := make([]string, 0, len(env))
		for k := range env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		lines := []string{"\t<key>EnvironmentVariables</key>", "\t<dict>"}
		for _, k := range keys {
			lines = append(lines, fmt.Sprintf("\t\t<key>%s</key>", xmlEscape(k)), fmt.Sprintf("\t\t<string>%s</string>", xmlEscape(env[k])))
		}
		lines = append(lines, "\t</dict>")
		envXML = strings.Join(lines, "\n")
	}

	return fmt.Sprintf(plistTemplate, xmlEscape(label), strings.Join(args, "\n"), xmlEscape(programArgs[0]), envXML, xmlEscape(logPath), xmlEscape(logPath))
}

func (m *launchdManager) writeJob(cfg *ServiceConfig) (string, error) {
	path, err := m.plistPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(cfg.LogPath), 0700); err != nil {
		return "", fmt.Errorf("create log dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", fmt.Errorf("create LaunchAgents dir: %w", err)
	}

	program := cfg.BinaryPath
	if app, ok := macapp.Executable(); ok {
		program = app
	}
	content := renderPlist(m.label(), append([]string{program}, cfg.Args...), cfg.LogPath, cfg.Env)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return "", fmt.Errorf("write plist: %w", err)
	}
	m.removeLegacyWrapper()
	return path, nil
}

func (m *launchdManager) removeLegacyWrapper() {
	if wrapper, err := m.legacyWrapperPath(); err == nil {
		os.Remove(wrapper)
	}
}

func (m *launchdManager) Install(cfg *ServiceConfig) error {
	path, err := m.plistPath()
	if err != nil {
		return err
	}
	_ = exec.Command("launchctl", "unload", path).Run()

	if _, err := m.writeJob(cfg); err != nil {
		return err
	}
	if err := exec.Command("launchctl", "load", path).Run(); err != nil {
		return fmt.Errorf("launchctl load: %w", err)
	}
	return nil
}

func (m *launchdManager) Start() error {
	path, err := m.plistPath()
	if err != nil {
		return err
	}

	if err := exec.Command("launchctl", "load", path).Run(); err != nil {
		return fmt.Errorf("launchctl load: %w", err)
	}

	return nil
}

func (m *launchdManager) Stop() error {
	path, err := m.plistPath()
	if err != nil {
		return err
	}

	if err := exec.Command("launchctl", "unload", path).Run(); err != nil {
		return fmt.Errorf("launchctl unload: %w", err)
	}

	return nil
}

func (m *launchdManager) Uninstall() error {
	path, err := m.plistPath()
	if err != nil {
		return err
	}

	_ = exec.Command("launchctl", "unload", path).Run()

	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove plist: %w", err)
	}

	m.removeLegacyWrapper()

	return nil
}

func (m *launchdManager) Status() (string, error) {
	out, err := exec.Command("launchctl", "list").Output()
	if err != nil {
		return "unknown", fmt.Errorf("launchctl list: %w", err)
	}

	label := m.label()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, label) {
			return "running", nil
		}
	}

	return "not running", nil
}

func (m *launchdManager) Installed() bool {
	path, err := m.plistPath()
	return err == nil && fileExists(path)
}
