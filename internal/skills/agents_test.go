package skills

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func connectedTo(sources ...string) func(string) bool {
	return func(s string) bool { return slices.Contains(sources, s) }
}

func readPointer(t *testing.T, dir, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, "obk-"+name, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestDefaultAgentSkills_FollowConnectedSources(t *testing.T) {
	got := DefaultAgentSkills(connectedTo("slack", "gmail"))
	for _, want := range []string{"slack-send", "slack-thread", "email-read", "email-send", "contacts-search"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	for _, unwanted := range []string{"whatsapp-send", "x-post", "schedule-task", "web-search"} {
		if slices.Contains(got, unwanted) {
			t.Errorf("unexpected %s", unwanted)
		}
	}
	if got := DefaultAgentSkills(connectedTo()); len(got) != 0 {
		t.Errorf("nothing connected, got %v", got)
	}
}

// Agents reject a skill whose frontmatter is not valid YAML or whose name
// differs from its folder, and they never report it to the user.
func TestInstallAgentSkills_EveryPointerLoadsAndLeadsToItsGuide(t *testing.T) {
	t.Setenv("OBK_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	var names []string
	for name := range builtinSkills {
		if !slices.Contains(assistantOnlySkills, name) {
			names = append(names, name)
		}
	}
	if _, err := InstallAgentSkills([]string{dir}, names); err != nil {
		t.Fatal(err)
	}

	for _, name := range names {
		parts := strings.SplitN(readPointer(t, dir, name), "---\n", 3)
		if len(parts) != 3 {
			t.Fatalf("%s: no frontmatter", name)
		}
		var front map[string]any
		if err := yaml.Unmarshal([]byte(parts[1]), &front); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if front["name"] != "obk-"+name || front["description"] == nil || front["description"] == "" {
			t.Errorf("%s: frontmatter = %v", name, front)
		}
		if _, ok := front["allowed-tools"]; ok {
			t.Errorf("%s pre-approves tools, so an agent could send without asking", name)
		}
		if !strings.Contains(parts[2], "`obk skills show "+name+"`") {
			t.Errorf("%s: body does not name its guide: %q", name, parts[2])
		}
		guide, _, err := SkillGuide(name)
		if err != nil {
			t.Errorf("%s: guide: %v", name, err)
		}
		for _, file := range []string{"REFERENCE.md", "schema.sql"} {
			if strings.Contains(guide, file) && !strings.Contains(guide, "--- "+file+" ---") {
				t.Errorf("%s: guide mentions %s but does not include it", name, file)
			}
		}
	}
}

func TestInstallAgentSkills_LeavesForeignSkillsAlone(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	handmade := filepath.Join(dir, "obk-slack-send")
	if err := os.MkdirAll(handmade, 0o755); err != nil {
		t.Fatal(err)
	}
	mine := "---\nname: obk-slack-send\ndescription: my own version\n---\n"
	if err := os.WriteFile(filepath.Join(handmade, "SKILL.md"), []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	// Home Manager links skills in from the Nix store.
	if _, err := InstallAgentSkills([]string{elsewhere}, []string{"email-read"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, "obk-email-read"), filepath.Join(dir, "obk-email-read")); err != nil {
		t.Fatal(err)
	}

	names := []string{"slack-send", "email-read", "slack-thread"}
	result, err := InstallAgentSkills([]string{dir}, names)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Conflicts) != 2 || len(result.Written) != 1 {
		t.Errorf("result = %+v", result)
	}
	removed, err := UninstallAgentSkills([]string{dir}, names)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || filepath.Base(removed[0]) != "obk-slack-thread" {
		t.Errorf("removed = %v", removed)
	}
	if got := readPointer(t, dir, "slack-send"); got != mine {
		t.Errorf("handmade skill changed: %q", got)
	}
	readPointer(t, elsewhere, "email-read")
}

func TestRefreshAgentSkills_UpdatesInstalledAndDropsRetired(t *testing.T) {
	dir := t.TempDir()
	if _, err := InstallAgentSkills([]string{dir}, []string{"slack-thread"}); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"slack-thread": "old text",
		"fax-send":     "from an older obk",
	} {
		path := filepath.Join(dir, "obk-"+name)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		content := "---\nname: obk-" + name + "\ndescription: d\nmetadata:\n  installed-by: obk\n---\n" + body
		if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	refreshed, err := RefreshAgentSkills(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(refreshed, []string{"slack-thread"}) {
		t.Errorf("refreshed = %v", refreshed)
	}
	if got := readPointer(t, dir, "slack-thread"); strings.Contains(got, "old text") {
		t.Errorf("stale pointer kept: %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("folder holds %v, want only obk-slack-thread", entries)
	}
}

// After an upgrade, ~/.obk/skills can hold files from the previous version.
func TestSkillGuide_PrefersBinaryOverStaleCopyButKeepsCustom(t *testing.T) {
	t.Setenv("OBK_CONFIG_DIR", t.TempDir())
	dir := filepath.Join(SkillsDir(), "slack-thread")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("stale copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveManifest(&Manifest{Skills: map[string]SkillEntry{"slack-thread": {Source: "obk"}}}); err != nil {
		t.Fatal(err)
	}
	guide, _, err := SkillGuide("slack-thread")
	if err != nil || strings.Contains(guide, "stale copy") || !strings.Contains(guide, "obk slack reply") {
		t.Errorf("guide = %q, %v", guide, err)
	}

	if err := InstallCustomSkill("slack-thread", "---\nname: slack-thread\ndescription: mine\n---\nmy rules", ""); err != nil {
		t.Fatal(err)
	}
	if guide, _, err = SkillGuide("slack-thread"); err != nil || !strings.Contains(guide, "my rules") {
		t.Errorf("custom guide = %q, %v", guide, err)
	}
}
