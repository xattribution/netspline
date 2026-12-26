# Netspline for Claude Code

Search, read, share and organize the files on your Netspline from Claude Code, approving each call. The plugin connects Netspline's MCP endpoint and adds five commands.

## Install

1. In Netspline, open **Settings**, **AIs**, **Add an AI**, **Another program**. If your server has no address outside your home yet, open **Settings**, **AIs**, **Make a key** instead. Tick the folders and choose **Make key**.
2. In Claude Code:
   ```
   /plugin install netspline --marketplace xattribution/netspline
   ```
3. Enter the address and the key that Netspline shows when Claude Code asks for them. The address ends in `/mcp`, as in `https://netspline.example.com/mcp`. If Netspline says that keys don't work at this address yet, an admin has to choose **Turn on** there. Claude Code keeps the key in your system's credential store.

Change either one later with `/plugin configure netspline`. Uninstalling the plugin deletes the stored key. If you remove the key in Netspline, access ends at once. If you installed the plugin when it was called `burrow`, it goes on working under that name after an update.

From a shell: `claude plugin install netspline --marketplace xattribution/netspline`, then `claude plugin configure netspline@netspline` to enter the values.

## Commands

| Command | What it does |
|---|---|
| `/netspline:find <description>` | Finds files from a plain description and lists the best matches |
| `/netspline:share <what> [options]` | Finds the file or folder and makes a link, with expiry, password, download limit or note taken from your words |
| `/netspline:links [path \| all]` | Lists your links, flags the exposed ones, and turns off the ones you pick |
| `/netspline:changes [span] [folder] [kind]` | Summarizes what was added, changed and deleted |
| `/netspline:drop <name>` | Makes an upload-only link so someone can send you files (admins only) |

You don't need the commands. Ask in your own words and Claude uses the Netspline tools directly.

## You approve every call

The plugin makes Claude Code ask you before every Netspline call, also in auto mode. In `dontAsk` mode, Claude Code refuses the calls instead.

Netspline also marks the tools that are set to **Ask** in the key. Claude Code asks before those in every mode, even if you allowed them in its settings, and it doesn't offer "don't ask again". A new key asks before each change or link. If you want the same for reading files, set those tools to **Ask** with **Choose each tool**.

## What Claude can do

You choose this for each key in Netspline, under **Settings**, **AIs**:

- **Tools:** **Choose each tool** sets each one to Off, Ask or On.
- **Folders:** the ones you tick, to read or also to change. Search, reading, links and edits all stay inside them.
- **Scripts can use it too:** off unless a script needs the same key.

A key never reaches further than the account that made it.

The tools cover searching, listing folders, reading text files, recent changes, links, shared folders and drops (admins), and editing: new folders, writing text files, moving and renaming, and deleting to Recently deleted. Uploading binary files, custom link names and editing an existing link stay in Netspline itself.

## Developing

```
claude --plugin-dir ./claude-plugin
claude plugin validate . --strict
claude plugin validate ./claude-plugin --strict
```

`--plugin-dir` doesn't prompt for the endpoint and token, so install from a local marketplace (`/plugin marketplace add ./`) to test them. Run `/reload-plugins` after editing a skill.
