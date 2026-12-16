package slack

import (
	"fmt"

	"github.com/73ai/openbotkit/config"
	slacksrc "github.com/73ai/openbotkit/source/slack"
	"github.com/73ai/openbotkit/source/slack/desktop"
	"github.com/charmbracelet/huh"
)

func SelectDesktopWorkspaces(creds []*desktop.Credentials) ([]*desktop.Credentials, error) {
	if len(creds) <= 1 {
		return creds, nil
	}

	options := make([]huh.Option[int], len(creds))
	for i, c := range creds {
		options[i] = huh.NewOption(fmt.Sprintf("%s (%s)", c.TeamName, c.TeamID), i).Selected(true)
	}

	var picked []int
	err := huh.NewForm(
		huh.NewGroup(
			huh.NewMultiSelect[int]().
				Title("Which Slack workspaces should obk connect to?").
				Options(options...).
				Value(&picked),
		),
	).Run()
	if err != nil {
		return nil, err
	}

	if len(picked) == 0 {
		return nil, fmt.Errorf("no Slack workspace selected")
	}
	selected := make([]*desktop.Credentials, 0, len(picked))
	for _, i := range picked {
		selected = append(selected, creds[i])
	}
	return selected, nil
}

// ConnectDesktopWorkspaces asks which workspaces to connect, and which one is
// the default when there are several. The caller saves cfg.
func ConnectDesktopWorkspaces(cfg *config.Config, creds []*desktop.Credentials) error {
	creds, err := SelectDesktopWorkspaces(creds)
	if err != nil {
		return err
	}
	names, err := AddDesktopWorkspaces(cfg, creds)
	if err != nil {
		return err
	}
	if all := workspaceNames(cfg.Slack); len(all) > 1 {
		err := huh.NewForm(
			huh.NewGroup(
				huh.NewSelect[string]().
					Title("Which workspace should obk use by default?").
					Description("Change it later with: obk slack auth default <workspace>").
					Options(huh.NewOptions(all...)...).
					Value(&cfg.Slack.DefaultWorkspace),
			),
		).Run()
		if err != nil {
			return err
		}
	}
	for i, name := range names {
		fmt.Printf("  Authenticated with workspace %q (team: %s)\n", name, creds[i].TeamName)
	}
	fmt.Printf("  Default workspace: %s\n", cfg.Slack.DefaultWorkspace)
	return nil
}

// AddDesktopWorkspaces stores credentials and records each workspace in cfg;
// the caller saves cfg.
func AddDesktopWorkspaces(cfg *config.Config, creds []*desktop.Credentials) ([]string, error) {
	var names []string
	for _, c := range creds {
		workspace := slacksrc.SanitizeWorkspaceName(c.TeamName)
		if err := slacksrc.SaveCredentials(workspace, c.Token, c.Cookie); err != nil {
			return nil, fmt.Errorf("save credentials for %s: %w", workspace, err)
		}
		addWorkspace(cfg, workspace, c.TeamID, c.TeamName, "desktop")
		names = append(names, workspace)
	}
	return names, nil
}

func addWorkspace(cfg *config.Config, name, teamID, teamName, authMode string) {
	if cfg.Slack == nil {
		cfg.Slack = &config.SlackConfig{}
	}
	if cfg.Slack.Workspaces == nil {
		cfg.Slack.Workspaces = make(map[string]config.SlackWorkspace)
	}
	cfg.Slack.Workspaces[name] = config.SlackWorkspace{TeamID: teamID, TeamName: teamName, AuthMode: authMode}
	if cfg.Slack.DefaultWorkspace == "" {
		cfg.Slack.DefaultWorkspace = name
	}
}
