package slack

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	slacksrc "github.com/73ai/openbotkit/source/slack"
	"github.com/spf13/cobra"
)

var usersCmd = &cobra.Command{
	Use:   "users <name>",
	Short: "Search people in a Slack workspace",
	Long: `Search people by name, handle or email, and print their user IDs. Every word
has to match. Deactivated people are left out.`,
	Example: `  obk slack users alice
  obk slack users "alice rao" --workspace acme --json`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, _, workspace, err := loadClientAndCache(nil)
		if err != nil {
			return err
		}
		query := strings.Join(args, " ")
		users, err := client.FindUsers(cmd.Context(), query)
		if err != nil {
			return err
		}

		if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
			if users == nil {
				users = []slacksrc.User{}
			}
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"workspace": workspace, "users": users})
		}
		if len(users) == 0 {
			return fmt.Errorf("nobody matches %q in workspace %q; try a shorter name, or --workspace (see obk slack auth list)", query, workspace)
		}
		fmt.Printf("Workspace: %s\n\n", workspace)
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tHANDLE\tNAME\tDISPLAY NAME\tEMAIL")
		for _, u := range users {
			var profile slacksrc.UserProfile
			if u.Profile != nil {
				profile = *u.Profile
			}
			fmt.Fprintf(w, "%s\t@%s\t%s\t%s\t%s\n", u.ID, u.Name, u.FullName(), profile.DisplayName, profile.Email)
		}
		return w.Flush()
	},
}

func init() {
	usersCmd.Flags().Bool("json", false, "Output as JSON")
}
