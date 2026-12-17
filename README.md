# ses

**Never lose an AI coding session again.**

`ses` keeps a local, searchable history of every session you run in Claude Code,
OpenAI Codex and the Claude desktop app. Find the session you're thinking of,
pick it up where it stopped, get back the log you pasted three weeks ago, see
what your tokens went on, and hand a session to a teammate. It all runs on
your machine, with no account.

```bash
go install github.com/timae/ses/cmd/ses@latest
ses scan              # index everything you already have
ses watch --install   # keep it indexed from now on
ses resume            # pick a session, continue it with full context
```

---

## Why ses

Claude Code and Codex write detailed transcripts to disk, but they don't help you
find old sessions, they don't let you continue work across tools, and they
delete old transcripts after a while. `ses` fills those gaps.

**One history across all your AI tools.**
Claude Code, Codex CLI and Claude desktop Cowork sessions go into one index.
Search by text, filter by project, date, model or tag, and never wonder again
*which* tool or terminal that conversation happened in.

**Resume with context, not from scratch.**
`ses resume --inject` starts a fresh Claude Code or Codex session that already
knows the original goal, your key prompts, where the last one stopped, and
which files it touched. It works across tools (continue a Codex session in
Claude Code), and across sittings: link related sessions and resume the whole
chain.

**Keeps what the tools throw away.**
Claude Code, Codex and the desktop app prune old transcripts. Anything `ses`
has indexed (prompts, replies, tool outputs, files touched, token usage)
stays in its index after the original file is gone.

**Get back what you pasted.**
That 90 KB log or JSON blob you pasted into some session? `ses pastes` lists
every large paste across all sessions, biggest first, with a guess at what it
is (log, JSON, XML…). `ses paste` gives it back byte for byte.

**Know where your tokens go.**
`ses stats` shows tokens per model and per day (including cache reads and
writes) across every tool, plus an API-equivalent cost estimate, so you can
compare models and spot the expensive sessions.

**Share safely.**
Send a teammate a link to a session, scrubbed of secrets, home paths and
credentials, which you preview before anything is uploaded. Links expire.
Handoff links work only once and drop the recipient straight into the session
with context. The share server is yours: a small Go binary you host yourself.

**Hand work to your team's idle machines (experimental).**
`ses ask "finish the flaky test"` from inside a repo queues the task with
your session context attached. A teammate who's out runs `ses away`, and
their machine picks it up and pushes a result branch. You get a notification.
Self-hosted, with an allowlist, token caps and an audit log on every machine.

**Zero effort, local first.**
A background daemon and a macOS menu bar app keep the index current and
one click away. The index is a single SQLite file in `~/.ses/`. Nothing leaves
your machine unless you run `ses share` or `ses handoff`.

---

## Quick start

**1. Install**

Download the binary for your machine (macOS or Linux, Intel or ARM) into `~/.local/bin`:

```bash
os=$(uname -s | tr '[:upper:]' '[:lower:]'); arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
mkdir -p ~/.local/bin
curl -fsSL "https://github.com/timae/ses/releases/latest/download/ses_${os}_${arch}.tar.gz" | tar -xz -C ~/.local/bin ses
```

> Make sure `~/.local/bin` is on your `PATH`
> (`export PATH="$HOME/.local/bin:$PATH"` in `~/.zshrc` or `~/.bashrc`).
> Each release also lists its archives and a `checksums.txt` on the
> [Releases page](https://github.com/timae/ses/releases).

Or, with Go 1.25+: `go install github.com/timae/ses/cmd/ses@latest` (binary in `~/go/bin`).

**2. Index your existing sessions**

```bash
ses scan
```

This reads `~/.claude/`, `~/.codex/` and the Claude desktop app's Cowork
sessions. Re-running it only re-reads files that changed.

**3. Keep it up to date automatically (recommended)**

```bash
ses watch --install    # background daemon, starts on login (macOS)
ses menu --install     # optional: menu bar app with search and recent sessions
ses update --auto weekly   # optional: install new releases automatically
```

**4. Use it**

```bash
ses list                       # recent sessions
ses search "refresh token"     # full-text search
ses resume                     # interactive picker → continue a session
ses stats                      # usage dashboard
```

Session IDs are short hashes; any unique prefix works (`ses show a3f2`).

### Staying up to date

```bash
ses update --check           # is there a newer release?
ses update                   # install it
ses update --channel main    # or track the newest commit instead of releases
ses update --auto weekly     # check and install every Monday at 10:00 (or: daily, off)
```

`ses update` updates the way you installed: a downloaded binary is replaced
with the new release download (checked against the release's checksums),
a `go install`ed one is rebuilt with Go, which also updates the menu bar app.
Either way it restarts the daemon, menu bar app and away worker so they run
the new version (`--no-restart` to skip). `--channel main` builds from source
and needs Go. It never replaces a
build that's newer than the release. Scheduled runs log to `~/.ses/update.log`;
`--auto` is macOS-only, so elsewhere put `ses update --quiet` in cron or a
systemd timer.

---

## What you can do

### Find a session

```bash
ses list --project myapp --since 2026-03-01      # filter by project, date, source, tag
ses list --source cowork                          # only Claude desktop sessions
ses search "migration rollback"                   # full-text over prompts and replies
ses show a3f2                                     # details, files touched, linked sessions
ses tag a3f2 auth,bugfix                          # tag it so you find it again
```

`ses resume` with no ID opens a fuzzy picker in the terminal: type to filter,
press Enter to continue that session.

The **menu bar app** (macOS) puts the same thing in your status bar: the last
five sessions, a search box, quick stats and the daemon's status. Click a
session to copy its resume command.

### Pick up where you left off

```bash
ses resume a3f2 --inject            # new Claude Code / Codex session, pre-briefed
ses resume a3f2 --target codex      # continue a Claude session in Codex (or vice versa)
ses resume a3f2 | pbcopy            # or just copy the briefing and paste it anywhere
```

The briefing is plain Markdown:

```markdown
# Session Resume: Fix authentication bug in login flow

## Context
- **Project**: /home/user/myapp
- **Git branch**: feature/auth-fix (at a1b2c3d4)
- **When**: 2026-03-20T13:22:16Z (2h15m)
- **Source**: claude (claude-opus-4-6)

## Original Goal
The login endpoint returns 401 even with valid credentials after the session migration...

## Key Prompts During Session
1. Can you check the session middleware?
2. The token validation is failing on refresh tokens specifically

## Where It Left Off
I've updated the refresh token validation but haven't run the full test suite yet...

## Files Touched
- [edit] src/auth/middleware.ts
- [edit] src/auth/tokens.ts
```

`--inject` writes this to a temp file and launches the right tool in the
session's project directory (Claude Code with `--append-system-prompt-file`,
Codex with `--cd`).

**Work that spans several sessions** can be linked and resumed as one:

```bash
ses link a3f2 b5c6 --reason "continuing auth fix"
ses link a3f2 --list                 # show the chain
ses resume a3f2 --chain --inject     # briefing covers every linked session, oldest first
```

**See what a session changed in git:**

```bash
ses diff a3f2 --stat                 # commits made during the session's time window
ses diff a3f2 --files-only
```

If the session recorded its starting commit (Codex does), the diff runs from
that commit to `HEAD`.

### Get back something you pasted

"I pasted a big log into Claude at some point, the model has forgotten it,
and I don't remember which session it was."

```bash
ses pastes                           # every paste ≥ 2 KB, biggest first
ses pastes --shape json --since 2026-03-01
```

```
SESSION     TURN   SIZE      SHAPE  WHEN         PREVIEW
9438865e    14     92.3KB    log    2026-03-20   2026-03-20 14:38:44.964 DEBUG: [ContentDelivery.Uploader…
fb07663f    23     11.0KB    json   2026-03-09   [{"name":"Alt-Svc","value":"h3=…"}]
```

```bash
ses paste 9438865e --turn 14 > recovered.log     # exactly what you pasted
ses paste 9438865e --grep "ERROR|FATAL"          # or search one session's turns
```

`ses` stores every user turn in full, so pastes from sessions you indexed
months ago show up too.

### See where your tokens go

```bash
ses stats                                    # everything
ses stats --source codex --since 2026-12-01  # any combination of filters
```

```
╔══════════════════════════════════════════╗
║            SESSION STATISTICS            ║
╠══════════════════════════════════════════╣
║ Total sessions                       142 ║
║ This week                             18 ║
║ Median duration                   1h 34m ║
║ Avg messages/session                  36 ║
║ Total tool calls                    4291 ║
╠══════════════════════════════════════════╣
║                BY SOURCE                 ║
║                                          ║
║   claude                       82  (57%) ║
║   codex                        36  (25%) ║
║   cowork                       24  (16%) ║
╠══════════════════════════════════════════╣
║                  TOKENS                  ║
║                                          ║
║   Input                           210.4k ║
║   Output                            2.9M ║
║   Cache write                      14.2M ║
║   Cache read                      402.7M ║
║   Cache hit rate                     96% ║
║   Total                           420.0M ║
║   API calls                         2210 ║
║                                          ║
║   By model               in+out   ~API $ ║
║     claude-opus-5-5        2.1M     $262 ║
║     claude-sonnet-5-5    712.0k   $24.15 ║
║     gpt-6.3-astra        310.2k        - ║
║                                          ║
║   Est. API cost                     $286 ║
║   (unpriced tokens)                11.4M ║
║   list prices as of           2026-11-03 ║
╠══════════════════════════════════════════╣
║           TOKENS (last 7 days)           ║
║                                          ║
║  Mon 03/24  ████████████  58.1M          ║
║  Tue 03/25  ████░░░░░░░░  19.0M          ║
║  ...                                     ║
╚══════════════════════════════════════════╝
```

The dashboard also shows sessions by model, top projects, a 7-day activity
chart and top tags. A few things worth knowing:

- **Est. API cost** prices each model's tokens at Anthropic's published list
  prices (dated in the output). On a subscription seat nothing is billed per
  token, so read it as an API-equivalent yardstick, not an invoice. Cache
  writes are priced at the 1-hour rate, which is what Claude Code uses.
  Non-Claude models show `-` and are counted as unpriced.
- **Median duration** is used because a session resumed days later has a
  multi-day span that would swamp an average.
- **Coverage:** token figures exist only for transcripts that were still on
  disk when `ses` first read them, which is another reason to run the daemon.

### Share a session

Show a teammate what happened (a bug repro, or a session where a prompting
technique worked well) with a link they open in a browser:

```bash
ses share a3f2 --dry-run                                  # see exactly what would be uploaded
ses share a3f2 --expires 7d --name "auth bug repro"       # upload; prints the URL
ses share list                                            # what you've shared, and when it expires
ses share revoke <share-id>                               # take it down early
```

Before upload, `ses` scrubs the transcript, and `--dry-run` shows you the
result and a report of what was removed. Nothing leaves your machine on a dry
run.

| Rule | Removes |
|---|---|
| `path` | Your home directory, replaced with `~` everywhere |
| `git-remote` | Credentials in URLs like `https://user:token@host/…` |
| `secret` | API keys (OpenAI, Anthropic, GitHub, AWS), bearer tokens, JWTs, private-key blocks, `FOO_TOKEN=…` assignments |
| `long-paste` | Truncates any single message over 8 KB |

`--redact=strict` also removes email addresses and URL paths, and truncates at
2 KB. If you find a secret shape that slips through, please
[open an issue](https://github.com/timae/ses/issues), describing the *shape*,
never the secret itself.

Anyone with a share URL can read it, so choose the expiry to match how
sensitive the code is. Sharing needs a share server; see
[Self-hosting the share server](#self-hosting-the-share-server).

### Hand a session to a teammate

When you're stuck mid-task and want someone else to continue, a handoff gives
them the session with context, not just something to read:

```bash
# You
ses handoff a3f2 --note "refresh works, test flaky at tokens_spec.rb:142" --chain
# → prints a single-use URL; send it by DM

# Your teammate, in their checkout of the project
ses resume --from https://share.example.com/s/abc
```

Their Claude Code starts with your note at the top, a summary of the
transcript, the files touched and any linked sessions, all scrubbed like a
share. Handoff links differ from shares in three ways:

- **Single use.** The first claim deletes it on the server; a forwarded link returns 404.
- **The browser page doesn't reveal the transcript**, only the note, metadata and the command to run.
- **Shorter default expiry:** 24 hours instead of 7 days.

### For teams: Fleet (experimental)

Fleet lets teammates hand tasks to each other's idle machines. You're stuck
or out of time; someone else is on holiday with a machine that could be
working. Tasks run on the volunteer's machine, under their own login.

> **Check your plan's terms before enrolling anyone.** Seats are licensed per
> person. Fleet never shares credentials, but it does let other people's tasks
> use an absent person's seat. Whether that's allowed under your agreement is
> a question for your Anthropic account team, not something this tool can settle.

**Join** with the command from your invite (admins create one with `ses fleet invite <email>`):

```bash
ses fleet join https://fleet.example.com/j/7KqF…
```

**Ask for help** from inside the repo you're working in:

```bash
ses ask "finish the flaky refresh-token test"
```

`ses` fills in the repo (your `origin`), the branch to start from (your
current pushed branch) and context from your latest session in this repo,
redacted like a share. When a result branch is ready, the `ses` daemon sends
a notification. `ses fleet` shows who's away and how your requests are going;
`ses fleet task <id>` shows the agent's summary of what it did.

**Lend your machine** while you're out:

```bash
ses away --until monday      # or: 3d, 12h, tomorrow, 2026-12-24; no --until = until ses back
ses back                     # stop now; a task in flight is stopped and requeued
```

With no setup, away mode only takes tasks for repos you've already worked
on from this machine, spends at most 2M tokens a day, and runs in the
background, ending by itself at `--until`. `ses away status` shows what ran;
`ses away config` changes the defaults (repo allowlist, daily cap, time
windows, allowed tools, timeout).

Safety rails:

- **Nothing runs outside the allowlist.** By default that's the repos you've
  worked on locally; `ses away config --allow-repo` adds others (an org URL
  like `github.com/acme` allows all its repos).
- **Restricted permissions.** Runs use `--permission-mode acceptEdits` and a
  configurable `--allowedTools` set, never `--dangerously-skip-permissions`.
- **Budgets are enforced live.** A run stops the moment it crosses its token
  or turn budget. Weighted tokens = `input + output + cache_write + cache_read/10`.
- **Three ways to stop it:** `ses back` on the machine, `ses fleet cancel` per
  task, or an admin re-inviting or disabling the seat.
- **Two audit trails:** the coordinator logs every task event, and each
  machine keeps `~/.ses/worker/audit.jsonl` so its owner sees what ran under
  their account.

Setting up a coordinator, including a step-by-step Deploio deployment, is in
[Self-hosting the fleet coordinator](#self-hosting-the-fleet-coordinator).

---

## Reference

### Commands

| Command | What it does |
|---|---|
| `ses scan [--full]` | Index sessions from all sources (`--full` re-reads everything) |
| `ses watch [--install \| --uninstall \| --status]` | Keep the index current in the background |
| `ses menu [--install \| --uninstall]` | macOS menu bar app |
| `ses list` | Browse sessions (`--since`, `--until`, `--project`, `--source`, `--tag`, `--limit`) |
| `ses search <query>` | Full-text search |
| `ses show <id>` | Session details |
| `ses tag <id> <tags> [--remove]` | Add or remove comma-separated tags |
| `ses resume [<id>]` | Briefing for a session; no ID opens the picker (`--inject`, `--chain`, `--target`, `--from`) |
| `ses link <id> <id> [--reason]` | Link sessions into a chain (`--list` to view) |
| `ses diff <id>` | Git changes made during a session (`--stat`, `--files-only`) |
| `ses pastes` | List large pastes (`--min`, `--shape`, `--since`, `--project`, `--limit`) |
| `ses paste <id>` | Print a session's user turns (`--turn N`, `--grep PATTERN`) |
| `ses stats` | Usage dashboard (`--since`, `--until`, `--project`, `--source`) |
| `ses share <id>` | Redacted, expiring share link (`--dry-run`, `--expires`, `--name`, `--redact=strict`; `login`, `list`, `revoke`) |
| `ses handoff <id>` | Single-use handoff link (`--note`, `--expires`, `--chain`) |
| `ses ask "<task>"` | Hand a task to a teammate's idle machine (fleet, experimental) |
| `ses away [--until …]` / `ses back` | Lend this machine to the fleet while you're out |
| `ses fleet` | Fleet overview; `init`, `invite`, `join`, `task`, `cancel`, `report` |
| `ses update` | Update to the newest release (`--check`, `--channel main`, `--auto daily\|weekly\|off`, `--force`, `--no-restart`) |

`--db <path>` on any command uses a different index (default `~/.ses/index.db`). `ses --version` prints the installed version.

### What gets indexed

| Source | Where `ses` reads it | What it keeps |
|---|---|---|
| **Claude Code** | `~/.claude/` | Prompts and replies, tool calls and outputs, files read/edited, git branch, model, token usage |
| **Codex CLI** | `~/.codex/` | Prompts and replies, commands run, git branch/commit, model, token usage |
| **Claude desktop: Cowork** | `~/Library/Application Support/Claude/local-agent-mode-sessions/` (override: `ses scan --cowork-home`) | Same as Claude Code; the project is the folder you selected in Cowork |
| **Claude desktop: Code tab** | `~/.claude/` | Indexed as Claude Code |
| **Claude desktop: Chat tab** | n/a | Not available: chats are stored only on Anthropic's servers |

The daemon watches the Claude Code and Codex folders for changes and checks
the Cowork folder every 5 minutes.

### Storage and privacy

- The index is one SQLite file: `~/.ses/index.db`. Transcripts are referenced
  in place, not copied.
- Nothing is sent anywhere except by `ses share`, `ses handoff`, `ses update`
  (which asks the Go module proxy for the newest version), and (if you
  enrolled) Fleet heartbeats, which carry daily token counts, your hostname,
  `ses` version and worker status, but no prompts or code.
- Logs: `~/.ses/watch.log` (daemon), `~/.ses/menu.log` (menu bar app),
  `~/.ses/update.log` (scheduled updates).
- **The index isn't fully disposable.** Deleting it and running `ses scan`
  rebuilds whatever transcripts are still on disk, but sessions whose original
  files have been pruned exist only in the index.

### Running in containers

`ses` reads session data from the local filesystem. If Claude Code or Codex
runs in a container, DevContainer or remote VM, make that data visible to the
host by mounting it:

```bash
docker run -v ~/.claude:/root/.claude -v ~/.codex:/root/.codex your-image
```

```json
// .devcontainer/devcontainer.json
{
  "mounts": [
    "source=${localEnv:HOME}/.claude,target=/root/.claude,type=bind",
    "source=${localEnv:HOME}/.codex,target=/root/.codex,type=bind"
  ]
}
```

Then run `ses` on the host as usual. Alternatives: install `ses` inside the
container (`go install github.com/timae/ses/cmd/ses@latest`; no daemon or menu
bar there), or `docker cp` the folders out and run `ses scan`.

### Self-hosting the share server

A small Go service: upload, browser view, raw download, revoke, and a sweeper
that deletes expired shares. It stores files in one directory.

```bash
docker build -f cmd/share-server/Dockerfile -t ses-share-server .
docker run --rm -p 8080:8080 -v ses-share-data:/data \
  -e SHARE_BEARER=$(openssl rand -hex 24) \
  -e SHARE_PUBLIC_URL=https://share.example.com \
  ses-share-server

# then, on each machine
ses share login --url https://share.example.com --token <SHARE_BEARER>
```

| Env | Required | Default | Purpose |
|---|---|---|---|
| `SHARE_BEARER` | yes | | Token the CLI sends to upload and revoke |
| `SHARE_PUBLIC_URL` | yes | | External base URL used in share links |
| `SHARE_DATA_DIR` | no | `/data/shares` (container), `./data/shares` (local) | Storage directory |
| `SHARE_ADDR` | no | `:8080` | Listen address |
| `SHARE_SWEEP_INTERVAL` | no | `15m` | How often expired shares are deleted |
| `SHARE_MAX_BODY_BYTES` | no | `10485760` | Upload size limit (10 MB) |

Runs on any container platform with a persistent volume at `/data`; a
nightly volume snapshot is enough backup. It stores shares on local disk, so
it does **not** yet run on Deploio, whose app disk is wiped on every deploy.

### Self-hosting the fleet coordinator

The coordinator is one Go binary with a Dockerfile. It keeps seats, usage and
the task queue in PostgreSQL (or a SQLite file for local runs).

#### On Deploio

[Deploio](https://deplo.io) builds the image from this repository and injects
the credentials of an attached database, so no configuration file is needed.
You need [`nctl`](https://docs.nine.ch/docs/nctl/) and a copy of this
repository Deploio can reach.

1. Log in, then create a project and make it the default:

   ```sh
   nctl auth login
   nctl create project ses-fleet --wait
   nctl auth set-project ses-fleet
   ```

2. Create a PostgreSQL database. Economy (`postgresdatabase`) is plenty for a team:

   ```sh
   nctl create postgresdatabase fleet --wait
   ```

3. Create the application, attach the database as a service and set an
   admin token:

   ```sh
   nctl create application fleet \
     --git-url=https://github.com/timae/ses.git \
     --dockerfile \
     --dockerfile-path=cmd/fleet-server/Dockerfile \
     --service=db=postgresdatabase/fleet \
     --sensitive-env="FLEET_ADMIN_TOKEN=$(openssl rand -hex 24)" \
     --health-probe-path=/healthz
   ```

   Keep a copy of the token: you need it to add seats.

4. Get the app's URL (also in the `HOSTS` column of `nctl get application fleet`):

   ```sh
   nctl get application fleet -o json | jq -r '.status.atProvider.defaultURLs[0]'
   ```

5. Connect as the first admin, then invite your team:

   ```sh
   ses fleet init <app-url>          # asks for the admin token from step 3
   ses fleet invite sam@example.com  # prints a join command to send to Sam
   ```

The server creates its tables on first start. If you attach the database to an
existing app instead, run `nctl update application fleet --retry-release`
afterwards: Deploio injects service credentials only into new releases.

#### With Docker

```bash
docker build -f cmd/fleet-server/Dockerfile -t ses-fleet-server .

# with PostgreSQL
docker run -p 8080:8080 -e FLEET_ADMIN_TOKEN=… \
  -e FLEET_DB_URL=postgres://user:pass@db.example:5432/fleet ses-fleet-server

# or with a SQLite file on a volume
docker run -p 8080:8080 -e FLEET_ADMIN_TOKEN=… \
  -e FLEET_DB=/data/fleet.db -v fleet-data:/data ses-fleet-server
```

For a quick local run without Docker: `FLEET_ADMIN_TOKEN=dev go run ./cmd/fleet-server`
(SQLite in `./data/fleet.db`, port 8081).

#### Configuration

| Variable | Description |
|---|---|
| `FLEET_ADMIN_TOKEN` | Required. Bearer token for the admin endpoints that add, rotate and disable seats. |
| `FLEET_DB_URL` | PostgreSQL URL. If set, it is used as is and injected service credentials are ignored. |
| `FLEET_DB_SERVICE` | Reference name of the database service to use (`db` in `--service=db=...`). Only needed when more than one PostgreSQL service is attached. |
| `FLEET_DB_NAME` | Database name for a Business-tier service (`postgresql`), whose injected DSN only points at the server. Defaults to `postgres`; the database must exist. |
| `FLEET_DB` | Path of a SQLite file. Used only when no PostgreSQL is configured. |
| `FLEET_ADDR` | Listen address. Defaults to `0.0.0.0:$PORT` (Deploio sets `PORT`), else `:8081`. |
| `FLEET_SWEEP_INTERVAL` | How often expired leases and tasks are swept. Default `1m`. |
| `FLEET_DEFAULT_WEEKLY_BUDGET` | Weekly token budget given to people who join by invite, shown on the board. Default `0` (none). |

The coordinator chooses its database in this order: `FLEET_DB_URL`, then an
attached PostgreSQL service (`NINE_PGDB_<REF>_DSN` or `NINE_PG_<REF>_DSN`),
then `FLEET_DB`. If `PORT` is set and none of these is, it refuses to start
rather than keep its data on a container disk that's wiped on every deploy.

#### Adding people

```bash
ses fleet invite sam@example.com            # one-time join link, valid 7 days
ses fleet invite lea@example.com --admin    # she can invite others too
```

Lost a key, or someone left? Re-inviting a person gives them a new key and
the old one stops working. To lock someone out entirely, disable their seat
with the admin token:

```bash
curl -X PATCH -H "Authorization: Bearer $FLEET_ADMIN_TOKEN" -d '{"disabled":true}' \
  https://<app-url>/v1/admin/users/sam@example.com
```

`ses fleet report --since <date>` summarizes each seat's usage. Task prompts
and attached context can reference internal code: keep join links, keys and
the admin token private, and put the coordinator behind your own network
controls if your platform offers them.

### Building from source

```bash
git clone https://github.com/timae/ses.git && cd ses
go build -o ses ./cmd/ses
CGO_ENABLED=1 go build -o ses-menu ./cmd/ses-menu   # menu bar app: macOS, Xcode CLI tools
go test ./...
```

```
cmd/
  ses/, ses-menu/          CLI and menu bar entry points
  share-server/            share link service (Dockerfile)
  fleet-server/            fleet coordinator (Dockerfile)
  *.go                     one file per command
internal/
  scanner/                 Claude Code, Codex and Cowork parsers (incl. token usage)
  db/                      SQLite + FTS5 index, stats, links, usage
  pricing/                 API list prices for the cost estimate
  resume/                  briefing generator
  redact/                  scrubbing for share and handoff
  shape/                   paste type detection
  display/, picker/, tray/ terminal output, picker, menu bar
  shareserver/             share server handlers and storage
  fleet/, fleetclient/,
  worker/                  fleet coordinator, client, opt-in worker
  gitutil/, model/         git helpers, shared types
```

Built with [cobra](https://github.com/spf13/cobra),
[modernc.org/sqlite](https://modernc.org/sqlite) (pure Go, no CGo),
[fsnotify](https://github.com/fsnotify/fsnotify),
[bubbletea](https://github.com/charmbracelet/bubbletea) and
[menuet](https://github.com/caseymrm/menuet).

## License

MIT
