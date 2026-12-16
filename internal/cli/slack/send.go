package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	slacksrc "github.com/73ai/openbotkit/source/slack"
	"github.com/spf13/cobra"
)

var sendCmd = &cobra.Command{
	Use:   "send",
	Short: "Send a message or files to a Slack channel or person",
	Long: `Send a new message to a Slack channel or a direct message to a person, as you.

--to takes a channel (name, ID or URL) or a person (user ID, email, @handle or
"@Full Name"). Find the user ID with: obk slack users <name>. If a handle or name
matches several people, the candidates are listed and nothing is sent. The body comes from --text or from stdin; piped stdin
wins. It is sent verbatim, so Slack mrkdwn is your responsibility. The message
posts immediately, with no confirmation prompt.`,
	Example: `  obk slack send --to general --text "deploy is done"
  obk slack send --to U01ABC23DEF --text "test log attached" --file ./device-test.log
  obk slack send --to alice@example.com --file before.png --file after.png`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		to, _ := cmd.Flags().GetString("to")
		if to == "" {
			return fmt.Errorf("pass --to with a channel or a person")
		}
		text, files, err := readContent(cmd)
		if err != nil {
			return err
		}

		client, _, workspace, err := loadClientAndCache(nil)
		if err != nil {
			return err
		}
		channelID, err := client.ResolveDestination(cmd.Context(), to)
		if err != nil {
			return fmt.Errorf("workspace %q: %w", workspace, err)
		}
		return deliver(cmd.Context(), client, channelID, "", text, files)
	},
}

func readContent(cmd *cobra.Command) (string, []string, error) {
	text, _ := cmd.Flags().GetString("text")
	files, _ := cmd.Flags().GetStringArray("file")
	if err := slacksrc.CheckUploads(files); err != nil {
		return "", nil, err
	}
	piped, err := readPipedStdin()
	if err != nil {
		return "", nil, err
	}
	if piped != "" {
		text = piped
	}
	if text == "" && len(files) == 0 {
		return "", nil, fmt.Errorf("empty message; pass --text, --file, or pipe the body on stdin")
	}
	return text, files, nil
}

// deliver posts to a channel, or to a thread in it when rootTS is set, and
// prints the result as JSON.
func deliver(ctx context.Context, client *slacksrc.Client, channelID, rootTS, text string, files []string) error {
	out := map[string]any{"channel_id": channelID}
	if rootTS != "" {
		out["thread_id"] = slacksrc.TSToMessageID(rootTS)
	}

	if len(files) > 0 {
		uploaded, err := client.UploadFiles(ctx, channelID, text, rootTS, files)
		if err != nil {
			return fmt.Errorf("send files: %w", err)
		}
		out["files"] = uploaded
	} else {
		ts, err := client.PostMessage(ctx, channelID, text, rootTS)
		if err != nil {
			return fmt.Errorf("post message: %w", err)
		}
		out["ts"] = ts
		out["message_id"] = slacksrc.TSToMessageID(ts)
		if link, err := client.GetPermalink(ctx, channelID, ts); err == nil {
			out["permalink"] = link
		} else {
			fmt.Fprintf(os.Stderr, "posted, but could not fetch permalink: %v\n", err)
		}
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func init() {
	sendCmd.Flags().String("to", "", "Channel name, ID or URL, or a person's user ID, email or @handle")
	sendCmd.Flags().String("text", "", "Message body; omit to read from stdin")
	sendCmd.Flags().StringArray("file", nil, "File to attach; repeat for several")
}
