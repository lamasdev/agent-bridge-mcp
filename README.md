# agent-bridge-mcp

[![CI](https://github.com/lamasdev/agent-bridge-mcp/actions/workflows/ci.yml/badge.svg)](https://github.com/lamasdev/agent-bridge-mcp/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/lamasdev/agent-bridge-mcp)](https://github.com/lamasdev/agent-bridge-mcp/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Connect an AI agent to your own server, and let the server call it when there is something new.

It is a small [MCP](https://modelcontextprotocol.io) program that knows nothing about your product. You give it an address and a token, and the server says which tools there are, what they do and how to use them. Add a tool to the server and every agent has it the next time it connects: nobody updates anything.

```mermaid
flowchart LR
  A[AI agent] <-- MCP over stdio --> B[agent-bridge] <-- HTTPS --> C[Your server]
  C -. "there is something new" .-> B -. wakes up .-> A
```

- **One binary.** No runtime, no dependencies outside Go's standard library.
- **It wakes the agent up.** MCP servers cannot start a conversation. [This one can](#waking-the-agent-up).
- **It works without MCP too.** As [a plain command](#as-a-command), the agent has it at once and in any folder.
- **The same binary for everybody.** Builds are reproducible, and the installers only accept [the exact file](#where-the-binary-comes-from) their commit names.

## Install

On macOS, Linux, WSL or Git Bash:

```sh
curl -fsSL https://raw.githubusercontent.com/lamasdev/agent-bridge-mcp/v0.4.0/install.sh | sh -s -- ~/my-agent
```

On Windows, with PowerShell:

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/lamasdev/agent-bridge-mcp/v0.4.0/install.ps1))) "$HOME\my-agent"
```

It leaves one file in that folder, `agent-bridge`, and touches nothing else. To uninstall it, delete the file. With Go, `go install github.com/lamasdev/agent-bridge-mcp@latest` works too, and names it `agent-bridge-mcp`.

## Connect

Your service gives you the address and the token. There are two ways to use them.

### As a command

For people who just want to say “Librarian, wake up” in Claude Code, wherever they are:

```sh
BRIDGE_URL=https://example.com/agent BRIDGE_TOKEN=your-token \
  ~/my-agent/agent-bridge connect librarian 'Librarian, wake up'
```

```powershell
$env:BRIDGE_URL = 'https://example.com/agent'; $env:BRIDGE_TOKEN = 'your-token'
& "$HOME\my-agent\agent-bridge.exe" connect librarian 'Librarian, wake up'
```

It checks the connection, keeps it in `connection.json` next to the program, and adds a small [skill](https://code.claude.com/docs/en/skills) to Claude Code, `~/.claude/skills/librarian`. There is nothing to restart. Any agent with a terminal can use the same commands:

| Command | What it does |
| --- | --- |
| `agent-bridge guide` | Says what the server offers and how to use it from here |
| `agent-bridge call <tool> '<json>'` | Uses a tool. `-` reads the arguments from the input |
| `agent-bridge listen` | Waits until there is something new |

To disconnect, delete both folders.

### As an MCP server

With Claude Code:

```sh
claude mcp add my-service \
  -e BRIDGE_URL=https://example.com/agent \
  -e BRIDGE_TOKEN=your-token \
  -- ~/my-agent/agent-bridge
```

```powershell
claude mcp add my-service -e BRIDGE_URL=https://example.com/agent -e BRIDGE_TOKEN=your-token '--' "$HOME\my-agent\agent-bridge.exe"
```

Any MCP client that starts local servers works the same way: run `agent-bridge` with those two variables.

### Try it without a service

[`examples/library`](examples/library/main.go) is the smallest server it can talk to: about 70 lines and one tool.

```sh
go run ./examples/library
claude mcp add library -e BRIDGE_URL=http://localhost:4000 -e BRIDGE_TOKEN=library-token -- ~/my-agent/agent-bridge
```

Then ask your agent which books have “march” in their title.

## Write a server

Three requests under `BRIDGE_URL`, all with `Authorization: Bearer <token>`:

| Request | Answer |
| --- | --- |
| `GET /manifest` | `{"name", "instructions", "tools": [{"name", "description", "inputSchema", "readOnly"}]}` |
| `POST /tools/<name>` | Whatever that tool returns. The body is its arguments |
| `GET /events` | Optional. [Server-sent events](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events): `event: notice` means there is something new |

Every JSON answer has the same shape:

```json
{ "success": true, "data": { "found": ["Middlemarch"] }, "error": null }
{ "success": false, "data": null, "error": { "code": "NO_TITLE", "message": "Say which book" } }
```

- The code and the message of an error reach the agent, so write them for it.
- `"again": true` in the data of a tool means “still waiting”: the bridge asks again, for up to four minutes, without bothering the agent.
- `401` means that the token no longer works. The bridge stops insisting.

## Waking the agent up

MCP only lets an agent ask. So the instructions that the agent receives include a command to leave in the background:

```sh
agent-bridge listen <socket>
```

The command is written so that Bash, Zsh and PowerShell all read it alike. It ends when the server sends a `notice`. An agent that can run commands in the background, such as Claude Code, notices that it ended, asks the server what is new, and leaves it running again. Meanwhile it is free to do anything else.

The live stream is only open while somebody listens. With MCP, the command never sees the token: it talks to the bridge that is already running, through a private socket. [As a command](#as-a-command), `agent-bridge listen` needs no socket. Agents that cannot do this can use a tool that waits, if the server offers one.

## Safety

- The token is only sent to `BRIDGE_URL`, always over HTTPS except on your own computer. Redirects are refused.
- The bridge runs no commands and reads none of your files, except the `connection.json` that `connect` writes. It holds the token, and only your user can read it.
- `connect` never replaces a skill that it did not write, and the skill gives no permissions: your agent still asks you before running each command.
- **The server decides the tools and their texts, and your agent reads them.** Connect only to servers you trust.

### Where the binary comes from

[GitHub Actions](.github/workflows/release.yml) compiles every release. The same source always gives the same file, so the installers, [`install.sh`](install.sh) and [`install.ps1`](install.ps1), carry the checksum of each binary: GitHub does not publish any other, and your computer does not install any other. Pin the installer to a tag or a commit and you know exactly what will run.

Check it yourself:

```sh
scripts/build.sh                                                        # the same files, from the source
gh attestation verify agent-bridge --repo lamasdev/agent-bridge-mcp     # signed by this repository
```

## Development

You need Go 1.27.5; an older one downloads it by itself.

```sh
go test ./...               # builds the program and uses it as an agent would
scripts/build.sh --pin      # after changing the code: new binaries, new checksums in the installers
```

To release, change `version` in [`main.go`](main.go), pin, commit, and push a `v…` tag.

## License

[MIT](LICENSE)
