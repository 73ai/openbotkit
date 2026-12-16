package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/73ai/openbotkit/config"
	"github.com/73ai/openbotkit/internal/skills"
	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
)

var skillsInstallCmd = &cobra.Command{
	Use:   "install [skill...]",
	Short: "Install obk skills into Claude Code, Codex and other agents",
	Long: `Install obk skills into the agents on this machine, so they can use obk.

Without skill names, it installs the skills for the sources you have connected.
Without --agent, it installs for every agent it finds. Claude Code reads
~/.claude/skills. Codex, Antigravity CLI (1.5.16 or later) and others read
~/.agents/skills. Run it again after you connect another source.`,
	Example: `  obk skills install
  obk skills install slack-send slack-thread
  obk skills install --agent claude --agent codex`,
	RunE: func(cmd *cobra.Command, args []string) error {
		agents, err := selectedAgents(cmd)
		if err != nil {
			return err
		}
		names := args
		if len(names) == 0 {
			cfg, err := config.Load()
			if err != nil {
				return fmt.Errorf("load config: %w", err)
			}
			names = skills.DefaultAgentSkills(func(s string) bool { return sourceConnected(cfg, s) })
			if len(names) == 0 {
				return fmt.Errorf("no sources connected; run obk setup, or name the skills to install")
			}
		}
		return installAgentSkills(agents, names)
	},
}

var skillsUninstallCmd = &cobra.Command{
	Use:   "uninstall [skill...]",
	Short: "Remove the skills obk installed into other agents",
	Long: `Remove the skills obk installed into other agents. Skills from anywhere else are
left alone. Codex, Antigravity CLI and others share ~/.agents/skills, so removing
a skill for one of them removes it for all.`,
	Example: `  obk skills uninstall
  obk skills uninstall slack-send --agent claude`,
	RunE: func(cmd *cobra.Command, args []string) error {
		agents, err := skills.Agents()
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("agent") {
			if agents, err = selectedAgents(cmd); err != nil {
				return err
			}
		}
		total := 0
		for _, dir := range agentDirs(agents) {
			names := args
			if len(names) == 0 {
				if names, err = skills.InstalledAgentSkills(dir); err != nil {
					return err
				}
			}
			removed, err := skills.UninstallAgentSkills([]string{dir}, names)
			for _, path := range removed {
				fmt.Printf("  x %s\n", path)
			}
			if err != nil {
				return err
			}
			total += len(removed)
		}
		fmt.Printf("  %d skills removed\n", total)
		return nil
	},
}

func selectedAgents(cmd *cobra.Command) ([]skills.Agent, error) {
	agents, err := skills.Agents()
	if err != nil {
		return nil, err
	}
	wanted, _ := cmd.Flags().GetStringArray("agent")
	if len(wanted) == 0 {
		agents = slices.DeleteFunc(agents, func(a skills.Agent) bool { return !a.Detected() })
		if len(agents) == 0 {
			return nil, fmt.Errorf("no agents found; pass --agent")
		}
		return agents, nil
	}
	var selected []skills.Agent
	for _, name := range wanted {
		i := slices.IndexFunc(agents, func(a skills.Agent) bool { return a.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("unknown agent %q; use %s", name, agentNames(agents))
		}
		selected = append(selected, agents[i])
	}
	return selected, nil
}

func agentNames(agents []skills.Agent) string {
	names := make([]string, len(agents))
	for i, a := range agents {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}

func agentDirs(agents []skills.Agent) []string {
	var dirs []string
	for _, a := range agents {
		if !slices.Contains(dirs, a.SkillsDir) {
			dirs = append(dirs, a.SkillsDir)
		}
	}
	return dirs
}

func installAgentSkills(agents []skills.Agent, names []string) error {
	result, err := skills.InstallAgentSkills(agentDirs(agents), names)
	if result != nil {
		for _, path := range result.Written {
			fmt.Printf("  + %s\n", path)
		}
		for _, path := range result.Conflicts {
			fmt.Printf("  ! %s was not installed by obk, left as it is\n", path)
		}
	}
	if err != nil {
		return err
	}
	fmt.Printf("  %d skill folders written for: %s\n", len(result.Written), agentNames(agents))
	return nil
}

func refreshAgentSkills(cfg *config.Config) error {
	agents, err := skills.Agents()
	if err != nil {
		return err
	}
	available := skills.DefaultAgentSkills(func(s string) bool { return sourceConnected(cfg, s) })
	for _, dir := range agentDirs(agents) {
		refreshed, err := skills.RefreshAgentSkills(dir)
		if err != nil {
			return fmt.Errorf("refresh skills in %s: %w", dir, err)
		}
		if len(refreshed) == 0 {
			continue
		}
		fmt.Printf("  %d skills refreshed in %s\n", len(refreshed), dir)
		missing := slices.DeleteFunc(slices.Clone(available), func(n string) bool { return slices.Contains(refreshed, n) })
		if len(missing) > 0 {
			fmt.Printf("  not installed there: %s (add with: obk skills install)\n", strings.Join(missing, ", "))
		}
	}
	return nil
}

func sourceConnected(cfg *config.Config, source string) bool {
	switch source {
	case "slack":
		return cfg.Slack != nil && len(cfg.Slack.Workspaces) > 0
	case "whatsapp":
		return slices.ContainsFunc(cfg.WhatsAppAccountList(), func(a config.WhatsAppAccountEntry) bool {
			return config.IsWhatsAppAccountLinked(a.Label)
		})
	}
	return config.IsSourceLinked(source)
}

// setupAgentSkills counts the sources picked in setup as connected, because
// some of them only log in after setup ends.
func setupAgentSkills(cfg *config.Config, picked []string) error {
	names := skills.DefaultAgentSkills(func(s string) bool {
		if s == "telegram" && slices.Contains(picked, "telegram_source") {
			return true
		}
		return s != "telegram" && slices.Contains(picked, s) || sourceConnected(cfg, s)
	})
	if len(names) == 0 {
		return nil
	}
	agents, err := skills.Agents()
	if err != nil {
		return err
	}

	fmt.Println("\n  -- Skills for your agents --")
	var chosen []string
	var options []huh.Option[string]
	for _, a := range agents {
		options = append(options, huh.NewOption(a.Title, a.Name))
		if a.Detected() && a.Name != "agents" {
			chosen = append(chosen, a.Name)
		}
	}
	err = huh.NewForm(
		huh.NewGroup(
			huh.NewMultiSelect[string]().
				Title("Which agents should be able to use obk?").
				Description("Installs skills for your connected sources. Agents found here are preselected.").
				Options(options...).
				Value(&chosen),
		),
	).Run()
	if err != nil {
		return err
	}
	agents = slices.DeleteFunc(agents, func(a skills.Agent) bool { return !slices.Contains(chosen, a.Name) })
	if len(agents) == 0 {
		fmt.Println("  Skipped. Install later with: obk skills install")
		return nil
	}
	return installAgentSkills(agents, names)
}

func init() {
	for _, cmd := range []*cobra.Command{skillsInstallCmd, skillsUninstallCmd} {
		cmd.Flags().StringArray("agent", nil, "Agent to use: claude, codex, agy or agents (~/.agents/skills); repeat for several")
		skillsCmd.AddCommand(cmd)
	}
}
