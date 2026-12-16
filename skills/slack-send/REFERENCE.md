## Command

```bash
obk slack send --to <channel-or-person> --text "<message>" [--file <path>]...
```

`--to` takes one of these:

- A channel: `general`, `#general`, a channel ID, or a channel URL
- A person: `@handle`, `"@Full Name"`, an email, or a user ID. This opens a direct message.

A bare name is always a channel. Put `@` before a person's name.

`--file` attaches a local file. Repeat it to send several files in one message. The text is optional
when a file is present. The body can also come from stdin, and piped stdin wins over `--text`.

To reply in an existing thread, use `obk slack reply` (see the `slack-thread` skill).

## Confirmation rules

- If the recipient and content are clear, send immediately.
- If the command lists several or similar people, it sent nothing. Ask the user to pick one, then pass the user ID.
- Check a file for secrets before you send it.

## Examples

```bash
obk slack send --to general --text "deploy is done"
obk slack send --to "@Alice Rao" --text "test log attached" --file ./device-test.log
obk slack send --to alice@example.com --file before.png --file after.png
```

## Notes

- Requires `obk slack auth login`.
- The message posts immediately as the user. There is no confirmation prompt.
- The text is sent verbatim. Write Slack mrkdwn (`*bold*`, not `**bold**`).
- With several workspaces connected, pass `--workspace <name>`. `obk slack auth list` shows the names.
