package cli

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/73ai/openbotkit/config"
	"github.com/73ai/openbotkit/internal/skills"
	"github.com/spf13/cobra"
)

var updateSkillsOnly bool

var updateCmd = &cobra.Command{
	Use:     "update",
	Short:   "Update obk binary and reinstall skills",
	Example: `  obk update`,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return fmt.Errorf("load config: %w", err)
		}

		exe, err := runningBinaryPath()
		if err != nil {
			return fmt.Errorf("locate running binary: %w", err)
		}
		if !updateSkillsOnly && nixManaged(exe) {
			fmt.Println("obk is installed by Nix; update it through your flake or profile")
		} else if !updateSkillsOnly {
			fmt.Println("Updating obk binary...")
			tag, updated, err := selfUpdate()
			if err != nil {
				return fmt.Errorf("update obk binary: %w", err)
			}
			if !updated {
				fmt.Printf("  obk %s is already the latest\n", tag)
			} else {
				fmt.Printf("  obk %s installed\n", tag)
				if err := reinstallServices(); err != nil {
					return err
				}
				// The new binary carries the new skills; this process still has the old ones.
				refresh := exec.Command(exe, "update", "--skills-only")
				refresh.Stdout, refresh.Stderr = os.Stdout, os.Stderr
				return refresh.Run()
			}
		}

		fmt.Println("Updating skills...")
		result, err := skills.Install(cfg)
		if err != nil {
			return fmt.Errorf("install skills: %w", err)
		}

		for _, name := range result.Installed {
			fmt.Printf("  + %s\n", name)
		}
		for _, name := range result.Skipped {
			fmt.Printf("  - %s (skipped)\n", name)
		}
		for _, name := range result.Removed {
			fmt.Printf("  x %s (removed)\n", name)
		}
		fmt.Printf("  %d skills installed, manifest updated\n", len(result.Installed))

		return refreshAgentSkills(cfg)
	},
}

func init() {
	updateCmd.Flags().BoolVar(&updateSkillsOnly, "skills-only", false, "Only update skills, skip binary self-update")
	rootCmd.AddCommand(updateCmd)
}
