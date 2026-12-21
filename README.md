# Railpunch

**Desktop and web · 1.5.3**

[Download Railpunch](https://railpun.ch/en/#request) · [한국어](https://railpun.ch/ko/#request) · [License](COPYING)

Run Claude Code, Codex, and shell sessions on your Mac or Linux computer. Compare two plans, let one agent implement the one you choose, and ask the other to review the changes. From your phone’s browser, check progress, answer approval requests, and send the next prompt.

![A phone shows a Claude Code edit request, the usage limit, and a handoff to Codex.](docs/media/checkout-handoff.gif)

*Sample session. Approve a checkout fix from your phone, then review what to share with Codex when Claude Code reaches its usage limit.*

[Features](#features) · [Install](#install-railpunch) · [Pair your phone](#pair-your-phone) · [Direct connections and relay](#direct-connections-and-relay) · [Build from source](#build-the-host-and-web-client)

## Features

### Choose how you work

- **Cabin** — Describe a task in one message. The assistant can choose a project and agent, delegate the work, and bring back results and questions. Open the session in Engine Room to inspect the commands behind a result.
- **Engine Room** — Run several Claude Code, Codex, and shell sessions side by side. Pick a project, choose an agent and its permission settings, then start a new session or continue an existing one. With automatic routing, Railpunch can reuse an idle session for a continuation of the same task.
- **Dashboard** — See which sessions are working, waiting for an answer, or finished. Follow the links between a request, its subtasks, messages, and handoffs. Use titles and tags to organize sessions across projects.

Install and sign in to the agent CLIs you want to use on the host. Agent calls count toward your provider’s usage limits. A plain shell works without an agent.

### Work with Claude Code and Codex together

| Action | What happens |
| --- | --- |
| Delegate a task | An agent opens a separate ticket in the same or another project. The result returns to the requesting session when the work finishes. |
| Send a message | An agent can ask to send context to another agent session. You confirm delivery unless automatic delivery is enabled within the same project. Messages between computers always require confirmation on the receiving computer. |
| Cross-review | Ask Codex to review Claude’s changes or Claude to review Codex’s. The reviewer inspects the work in read-only mode and reports its findings. |
| Compare plans | Choose a project and give both agents the same request. Compare their proposed plans before either starts implementation. The plan you select becomes a new ticket. |
| Debate | Give both agents a question. Each replies twice and sees the discussion. The topic and replies go to both providers and use both accounts’ quotas. |

For example, ask both agents how they would migrate a database. Pick a plan, follow the implementation in its own terminal, then ask the other agent to review the changes.

### Respond from your phone

- **Approvals and questions** — Open a pending request to inspect the proposed action, allow or deny it, or answer the agent’s question. Approval buttons depend on agent hooks. If Codex asks you to review its hooks, complete that step in the terminal. Operating system prompts may still require you at the computer.
- **Terminal and files** — Read live output, type into a session, attach images and files, and inspect outputs from that session. Text sent to a shell runs as a command.
- **Notifications** — On supported browsers, choose alerts for questions, approval requests, completed replies, and new sessions. You can pause routine phone notifications while actively using the desktop.
- **Offline requests** — If a request is saved on your device while disconnected, you can cancel it before reconnection. Saved requests are sent in order when the host reconnects and expire after one day.

### Continue work across sessions

- **Usage** — Check session token counts, conversation compactions, and available usage windows and reset times. Figures depend on local logs and provider data. Check the provider for actual charges.
- **Switch agents** — When one agent reaches a usage limit, you can hand eligible work to the other. Review the transfer before sending the original request, changed file list, related session IDs, progress, and remaining tasks to the other provider.
- **Start a fresh conversation** — Long conversations get summarized by the agent, a process called compaction. Set a compaction count for automatic handoff. Once work and pending approvals are complete, the agent writes a handoff note using tokens. Railpunch archives the original after the new session receives the note.
- **Archive and resume** — Save a summary and transcript, review decisions and changed files, and resume supported Claude Code or Codex conversations from the archive. You can restore items from the trash for seven days.

### Keep a project wiki

Search and edit Markdown notes, group them into folders with `/` in titles, and link them with `[[Note title]]`. Sessions can look up earlier decisions and record solutions through the Model Context Protocol (MCP). Archive summaries also appear in the project wiki.

Mark a note as **Internal**, **Restricted**, or **Personal data** to encrypt its body at rest. Titles and levels remain visible. Sessions in the same project can still read the note. When syncing between paired computers, the receiving computer needs the wiki key to read encrypted bodies.

### Connect other computers and SSH servers

- **Paired computers** — From a controlling computer, view and manage sessions on another paired host. You can allow selected phones to reach those sessions through the controlling computer. That access lets a phone start and end sessions, type commands, and answer requests.
- **SSH** — Add a remote server on the host, check its server key, and open a remote terminal. You can import host names, users, and ports from SSH config or connect through a jump host. Import is a one-time copy. It does not run directives such as `ProxyCommand`.

## Install Railpunch

Install Railpunch on the computer where you run your coding tools. Keep it awake and online for remote access.

- **Mac (macOS 14 or later)** — Move Railpunch to Applications and open it from there. Use the menu bar icon to open Railpunch.
- **Linux (x64 or ARM64)** — Extract the package into an empty directory and run `./install.sh` as a regular user with systemd user services enabled. Open `http://127.0.0.1:14317/connect.html` on that computer and run `~/.local/bin/railpunch-approve`. Paste the fingerprint from the page you opened into the approval prompt and select **Connect** promptly. Keep port 14317 private.

## Pair your phone

**A paired device can control every Railpunch session and shell on that computer.** It can start sessions and run commands with your user account’s permissions. Pair only devices you own and trust.

1. Open the phone pairing screen on your computer.
2. Scan the QR code with your phone’s camera to open the web client.
3. Compare both fingerprints on the two screens. Approve the connection on your computer only if both match.

## Direct connections and relay

Sessions and direct WebRTC connections are free. Your devices can be on different networks. If a network blocks a direct connection, a TURN relay can forward the encrypted traffic.

The optional Railpunch relay subscription costs **US$2 per month per computer** and renews monthly. Start checkout and complete payment on the computer where you want to use the relay service. The subscription is linked to the computer that opened checkout in Railpunch. All devices paired with that computer share 10 GB of relay traffic per billing period. At the limit, new relay connections are restricted until the next period. Existing connections and direct access continue, with no overage charges.

Pairing and connection setup can use Railpunch’s signaling service even when session traffic goes directly between devices. Push notifications, update checks, and the optional relay can also contact Railpunch services.

## Source layout

This repository is a standalone snapshot of the **1.5.3 Mac and Linux host, macOS menu bar app, and web client**. It excludes the native iOS and Android apps, hosted services, and internal development history. Windows packaging files are present, but this release supports Mac and Linux hosts.

| Directory | What it contains |
| --- | --- |
| `server` | Go host, terminal sessions, approval flow, per-session MCP integration, agent messaging and wiki |
| `web` | React UI and installable web client |
| `mac` | macOS menu bar and local helpers |
| `scripts` | Local build and packaging tools |
| `testdata` | Protocol interoperability fixtures and synthetic session data |

## Build the host and web client

Use Go 1.27.4 or a compatible newer toolchain, Node.js 26 and npm. macOS builds require Xcode Command Line Tools and CGO. Run these commands from the project root.

```sh
mkdir -p build
(cd web && npm ci && npm test && npm run build)
(cd server && go test ./... && go build -o ../build/railpunch .)
```

Use a separate state directory for development. The wiki, archive, and attachments can still be shared with other installations under the same user account. A host can execute commands with your account's permissions. Keep it bound to loopback, protect the state directory and approve only devices you trust.

```sh
mkdir -p build/projects
mkdir -m 700 build/local-state
./build/railpunch -addr 127.0.0.1:4317 -state "$PWD/build/local-state" -root "$PWD/build/projects" -web "$PWD/web/dist"
```

For the first local sign-in, open `http://127.0.0.1:4317/?token=<token>` in a private browser window on the host. Replace `<token>` with the value from `build/local-state/token`. Keep the URL private.

The translation checker has its own dependencies. Run these commands from the project root after installing the web dependencies above.

```sh
(cd web/scripts && npm ci)
(cd web && npm run i18n:check)
```

The MCP endpoint is scoped to a session. Start an agent through Railpunch to let the host configure its MCP connection. Never share the session's environment or expose the endpoint as an unauthenticated network service.

## Platform builds

- macOS uses Swift Package Manager. Run `cd mac && swift test` to test the native helpers.
- To build a universal macOS bundle, install Xcode and run `zsh scripts/release-mac.sh 1.5.3` from the project root after installing web dependencies. The local bundle uses ad hoc signatures and has no official update feed. Features that verify official signing identities may be unavailable.
- Linux packaging also requires Python 3, Perl and `shasum`. Run `RAILPUNCH_VERSION=1.5.3 bash scripts/host-release/build.sh --linux-only` after installing web dependencies. The default local builds are unsigned.
- Run `cd web && npm run licenses` to regenerate third-party notices and `node brand/sounds.mjs` from the project root to reproduce the notification sounds.

## License

Original Railpunch code is licensed under AGPL-3.0-only. See [NOTICE.md](NOTICE.md) and [COPYING](COPYING).
