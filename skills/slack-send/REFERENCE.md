## Command

```bash
obk slack send --to <channel-or-person> --text "<message>" [--file <path>]...
```

`--to` takes a channel (`general`, `#general`, ID or URL), or a person's user ID or email.
A bare name is always a channel.

`--file` attaches a local file. Repeat it to send several files in one message. The text is optional
when a file is present. The body can also come from stdin, and piped stdin wins over `--text`.

To reply in an existing thread, use `obk slack reply` (see the `slack-thread` skill).

## Send to a person

A name in the user's request is not a Slack username. Never put it in `--to`. Search first, then send
to the ID you found:

```bash
obk slack users "alice"
obk slack send --to U01ABC23DEF --text "test log attached" --file ./device-test.log
```

- One match, and it fits the request: send to that ID. Tell the user the full name and workspace you sent to.
- Several matches: show the names and emails, and ask the user to pick one. Send nothing yet.
- No match: try a shorter name or another spelling. Then check other workspaces, as below. Then ask the user.

## Pick the workspace

Every command uses the default workspace unless you pass `--workspace <name>`.
`obk slack auth list` shows the connected workspaces and marks the default. If the person or channel is
in another workspace, pass the same `--workspace` to both `users` and `send`. If you find matches in more
than one workspace, ask the user. Never change the default workspace unless the user asks. They can change
it with `obk slack auth default <name>`.

## Before you send

- If the recipient and content are clear, send immediately.
- Check a file for secrets before you send it.

## Send to a channel

```bash
obk slack send --to general --text "deploy is done"
obk slack send --to general --file before.png --file after.png
```

## Notes

- Requires `obk slack auth login`.
- The message posts immediately as the user. There is no confirmation prompt.
- The text is sent verbatim. Write Slack mrkdwn (`*bold*`, not `**bold**`).
