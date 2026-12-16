package skills

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	embeddedSkills "github.com/73ai/openbotkit/skills"
	"gopkg.in/yaml.v3"
)

const (
	agentSkillPrefix = "obk-"
	agentSkillMarker = "installed-by: obk"
)

// assistantOnlySkills need tools that only obk's own assistant has.
var assistantOnlySkills = []string{"schedule-task", "skill-creator"}

// Agent is a coding agent that loads skills from a folder in the home directory.
type Agent struct {
	Name      string
	Title     string
	SkillsDir string
	binary    string
	configDir string
}

func (a Agent) Detected() bool {
	if a.binary != "" {
		if _, err := exec.LookPath(a.binary); err == nil {
			return true
		}
	}
	_, err := os.Stat(a.configDir)
	return err == nil
}

func Agents() ([]Agent, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home directory: %w", err)
	}
	claudeDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if claudeDir == "" {
		claudeDir = filepath.Join(home, ".claude")
	}
	shared := filepath.Join(home, ".agents", "skills")
	return []Agent{
		{"claude", "Claude Code", filepath.Join(claudeDir, "skills"), "claude", claudeDir},
		{"codex", "Codex", shared, "codex", filepath.Join(home, ".codex")},
		{"agy", "Antigravity CLI", shared, "agy", filepath.Join(home, ".gemini", "antigravity-cli")},
		{"agents", "Other agents that read ~/.agents/skills", shared, "", filepath.Join(home, ".agents")},
	}, nil
}

// DefaultAgentSkills returns the skills worth installing for the connected sources.
func DefaultAgentSkills(connected func(source string) bool) []string {
	var names []string
	for name, meta := range builtinSkills {
		source := meta.RequiresAuth
		if len(meta.Scopes) > 0 {
			source = "gmail"
		}
		if source != "" && connected(source) {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		names = append(names, "contacts-search")
	}
	slices.Sort(names)
	return names
}

type AgentSkillsResult struct {
	Written   []string
	Conflicts []string
}

// InstallAgentSkills writes a pointer to each skill into the given folders. The
// pointer sends the agent to "obk skills show", so the guide always matches the
// installed obk. Skills that obk did not install are left alone.
func InstallAgentSkills(dirs, names []string) (*AgentSkillsResult, error) {
	content := make(map[string][]byte, len(names))
	for _, name := range names {
		if _, ok := builtinSkills[name]; !ok {
			return nil, fmt.Errorf("unknown skill %q", name)
		}
		if slices.Contains(assistantOnlySkills, name) {
			return nil, fmt.Errorf("skill %q only works inside the obk assistant", name)
		}
		pointer, err := agentSkill(name)
		if err != nil {
			return nil, err
		}
		content[name] = pointer
	}

	result := &AgentSkillsResult{}
	for _, dir := range dirs {
		for _, name := range names {
			path := filepath.Join(dir, agentSkillPrefix+name)
			if _, err := os.Lstat(path); err == nil && !ownsAgentSkill(path) {
				result.Conflicts = append(result.Conflicts, path)
				continue
			}
			if err := os.MkdirAll(path, 0o755); err != nil {
				return result, fmt.Errorf("create skill folder: %w", err)
			}
			if err := os.WriteFile(filepath.Join(path, "SKILL.md"), content[name], 0o644); err != nil {
				return result, fmt.Errorf("write skill: %w", err)
			}
			result.Written = append(result.Written, path)
		}
	}
	return result, nil
}

// InstalledAgentSkills returns the names of the skills obk installed in dir.
func InstalledAgentSkills(dir string) ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, agentSkillPrefix+"*"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, path := range paths {
		if ownsAgentSkill(path) {
			names = append(names, strings.TrimPrefix(filepath.Base(path), agentSkillPrefix))
		}
	}
	return names, nil
}

// RefreshAgentSkills rewrites the skills obk installed in dir and removes the
// ones this version no longer ships.
func RefreshAgentSkills(dir string) ([]string, error) {
	installed, err := InstalledAgentSkills(dir)
	if err != nil {
		return nil, err
	}
	var current, retired []string
	for _, name := range installed {
		if _, ok := builtinSkills[name]; ok && !slices.Contains(assistantOnlySkills, name) {
			current = append(current, name)
		} else {
			retired = append(retired, name)
		}
	}
	if _, err := UninstallAgentSkills([]string{dir}, retired); err != nil {
		return nil, err
	}
	_, err = InstallAgentSkills([]string{dir}, current)
	return current, err
}

// UninstallAgentSkills removes the named skills from dirs, if obk installed them.
func UninstallAgentSkills(dirs, names []string) ([]string, error) {
	var removed []string
	for _, dir := range dirs {
		for _, name := range names {
			path := filepath.Join(dir, agentSkillPrefix+name)
			if !ownsAgentSkill(path) {
				continue
			}
			if err := os.Remove(filepath.Join(path, "SKILL.md")); err != nil {
				return removed, fmt.Errorf("remove skill: %w", err)
			}
			if err := os.Remove(path); err != nil {
				return removed, fmt.Errorf("remove skill folder: %w", err)
			}
			removed = append(removed, path)
		}
	}
	return removed, nil
}

func ownsAgentSkill(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	content, err := os.ReadFile(filepath.Join(path, "SKILL.md"))
	return err == nil && strings.Contains(string(content), agentSkillMarker)
}

// agentSkill omits allowed-tools: "Bash(obk *)" would let an agent send
// messages without asking the user.
func agentSkill(name string) ([]byte, error) {
	embedded, err := fs.ReadFile(embeddedSkills.FS, name+"/SKILL.md")
	if err != nil {
		return nil, fmt.Errorf("read skill %s: %w", name, err)
	}
	entry, err := parseFrontmatter(strings.NewReader(string(embedded)))
	if err != nil {
		return nil, fmt.Errorf("parse skill %s: %w", name, err)
	}
	description, err := yaml.Marshal(map[string]string{"description": entry.Description})
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, `---
name: %s%s
%smetadata:
  %s
---

Run `+"`obk skills show %s`"+` and follow the guide it prints. The output includes
every file the guide refers to, such as REFERENCE.md and schema.sql.
`, agentSkillPrefix, name, description, agentSkillMarker, name), nil
}

// SkillGuide returns everything a skill contains as one text. Built-in skills
// come from the binary unless the user replaced them with a custom one.
func SkillGuide(name string) (string, SkillEntry, error) {
	manifest, err := LoadManifest()
	if err != nil {
		return "", SkillEntry{}, fmt.Errorf("load manifest: %w", err)
	}
	entry, installed := manifest.Skills[name]
	meta, builtin := builtinSkills[name]

	files := os.DirFS(SkillsDir())
	if builtin && (!installed || entry.Source == "obk") {
		files = embeddedSkills.FS
		entry = SkillEntry{Source: "obk", Scopes: meta.Scopes, RequiresAuth: meta.RequiresAuth, Write: meta.Write}
	} else if !installed {
		return "", SkillEntry{}, fmt.Errorf("skill %q not found", name)
	}

	var guide strings.Builder
	for _, file := range []string{"SKILL.md", "REFERENCE.md", "schema.sql"} {
		content, err := fs.ReadFile(files, name+"/"+file)
		if os.IsNotExist(err) && file != "SKILL.md" {
			continue
		}
		if err != nil {
			return "", entry, fmt.Errorf("read %s: %w", file, err)
		}
		fmt.Fprintf(&guide, "\n--- %s ---\n%s", file, content)
	}
	return guide.String(), entry, nil
}
