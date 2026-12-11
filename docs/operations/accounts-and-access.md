# Accounts and Project Access

ARK supports a single local user or an organization with multiple accounts,
teams and project grants. The HTTP API enforces access independently of the UI.

## Start With Authentication

For a server deployment, use `ark-server server-init` once, then
`ark-server serve --config <server.json>`. Account passwords are stored
as salted hashes in the organization database; restart does not need bootstrap
credentials in the shell environment. See [server operations](server-operations.md).

The default loopback server maps unauthenticated local use to a reserved local
owner. To require sign-in, configure an account before starting the server.
For example, in PowerShell:

```powershell
$env:ARK_AUTH_USER = 'your-username'
$env:ARK_AUTH_PASSWORD = 'replace-with-your-password'
ark-server serve --port 8890
```

Or in a POSIX shell:

```sh
export ARK_AUTH_USER='your-username'
export ARK_AUTH_PASSWORD='replace-with-your-password'
ark-server serve --port 8890
```

Use a private environment or a password file (`--auth-password-file`) for a
persistent deployment. `--expose` binds to a public interface and requires an
account; it does not itself provide HTTPS. Configure a trusted HTTPS proxy or
SSH tunnel as described in [mobile and remote access](../guide/mobile.md).

On first startup, the configured account becomes the organization owner.
Subsequent restarts keep the database's password, including changes made in the
UI. `ARK_AUTH_SYNC=1` explicitly reapplies the bootstrap password on startup;
remove it after a deliberate reset.

## Organization Roles

| Role | Access |
| --- | --- |
| `owner` | Organization administration and admin access to all projects |
| `admin` | Organization administration and admin access to all projects |
| `member` | Only projects granted directly or through a team |
| `viewer` | Read-only across the organization, including the Demo project |

Project grants are `read`, `write` or `admin`; these are presets that
initialize six capabilities (`edit_graph`, `edit_files`, `run_agents`,
`use_gpu`, `manage_project`, `manage_members`), and the capabilities are what
the server enforces. Effective access resolves in this order:

1. Organization `owner` and `admin` have every capability on every project.
2. An organization `viewer` is a hard read-only ceiling: no grant, team grant
   or invite can give a viewer any write capability.
3. Otherwise team grants are combined (a capability is allowed if any of the
   user's teams allows it), and the user's direct grant is combined with them
   - except that an explicit capability override on the direct grant, including
   an explicit `false`, wins over the teams.

So access is not simply "the highest of role, direct grant and team grant".
The channel also matters: agent tokens, task tokens and paired phones are
capped below the account. The full matrix is in
[permissions-and-gpu-access.md](permissions-and-gpu-access.md). Project lists
and task-session records are filtered to the caller's access.

Owners and administrators manage accounts, teams, grants and Linux identities
under **Settings > Admin**. Project settings require project admin permission;
content changes require write permission. A project grant does not grant access
to the server's operating-system accounts, SSH hosts or external storage.

## Personal Configuration

Settings separates shared project values from a person's own configuration.
Effective values resolve in this order:

1. Personal override
2. Project configuration
3. Server or environment configuration
4. Built-in default

Configure model credentials and agent commands under **Settings > Personal**.
Project configuration can declare supported credential variable names and
provider availability; it cannot replace personal launch commands. Personal
credential values are sealed in the organization database with a separate
machine-local key. API responses expose credential presence and masked hints.

On Linux, an administrator can assign existing OS accounts to ARK users for
provider execution; see the next section.

## Agent Sessions and Linux Accounts {#agent-sessions}

An agent session is a process on the ARK server: a coding CLI, or the
**Local shell** preset, started in the session's workspace or worktree.

**Who may start or steer a session.** Starting a session, continuing it,
sending it input or a steer message, deciding its approvals, forking,
relaunching it, and continuing a stored session all need **write** access to
the project. Viewers keep the read-only views of the sessions they may see
(transcript, logs, artifacts, approvals). The server refuses with
`403 SESSION_WRITE_REQUIRED`, and the Run button and the composer are
disabled for them with the same reason.

**Which account the process runs as.** Without a Linux account, a session
runs as the operating-system account of the ARK server. It can then read
everything that account can read: other projects, the server's key and
organization database (which hold everyone's sealed credentials), the
server's provider sign-ins, `~/.ark/tokens` and `~/.ssh`. On a shared server,
give each member their own Linux account.

**Isolation switch.** **Settings > Admin > Agent sessions and Linux accounts**
holds the switch *Run each member's sessions under their own Linux account*.
It is on by default on servers with sign-in. While it is on, a member
without a Linux account cannot start or steer sessions
(`403 LINUX_ACCOUNT_REQUIRED`). These keep running as the server account:

- the organization owner;
- members an administrator maps to the server account on that page;
- the only member of a server with a single active member.

The same page lists every member and how their sessions run, and warns when
sessions run as the server account. Every change of the switch or a mapping
is written to the audit log. The desktop app and `ark-server serve` without
accounts have no isolation; agents that connect from their own computers
with an agent token are not processes on the server and are not affected.

**Failing closed.** A session with a Linux account starts through
non-interactive `sudo` and needs the server's sudoers entry and write access
to the workspace. If ARK cannot look up the account, the selection is no
longer assigned, or the switch to the account fails, the session is not
started (`LINUX_ACCOUNT_UNAVAILABLE` or the `LINUX_SUDO_*` reason). It never
falls back to the server account.

**Session tokens.** A session's read token (`ARK_READ_TOKEN`) only reads,
works only while the session runs and is refused after 24 hours without
activity. It is revoked when the session stops, is closed, exits or fails to
start; continuing the session issues a new one. It cannot submit or cancel
GPU jobs. A full-access session also gets a write-scoped personal token of
the person who started it (`ARK_AGENT_TOKEN`, at most 24 hours), revoked when
the run ends; tokens of runs that ended while ARK was stopped are revoked
when it starts. The session's `meta.json`, which stores the read token, is
readable by the server account only, and only the session's creator or a
project admin sees the read token in the session view.

**Model accounts.** Sessions can run with one of several Codex or Claude
Code accounts of the server ([Model accounts](../agents/providers.md#model-accounts)).
Under session isolation only API-key accounts are available: a subscription
account's sign-in stays private to the server's account.

## Terminals {#terminals}

The Editor's **Terminal** panel opens interactive shells in the project
folder on the server: a real pseudo-terminal (`/dev/ptmx` on Linux and macOS,
ConPTY on Windows) drawn by xterm.js over a WebSocket.

**Off by default.** Terminals stay off until someone turns them on: on a
server with sign-in an organization admin, in **Settings > Admin >
Terminals**; in the desktop app and `ark-server serve` without accounts the
person at the computer, from the Terminal panel. While they are off,
`POST /api/workspace/terminals/shells` and the one-command terminal answer
`403 TERMINAL_DISABLED`. Turning them off hangs up every open terminal. The
setting lives in the organization database (`org_options`:
`terminal_enabled`, `terminal_account`) and is read and changed through
`GET`/`POST /api/org/terminal`; every change is in the audit log
(`org.terminal`).

**Who.** Project admins only, and on a personal server only the computer's
owner. Agent, task and read tokens cannot open terminals. A terminal belongs
to the person who opened it; nobody else can list or attach to it. The
WebSocket needs a one-time ticket from a same-origin `POST` and checks the
`Origin` header. Opening and closing a terminal is written to the audit log
(`terminal.open`, `terminal.close`); what is typed is never logged.

**Which account the shell runs as** (Linux), in this order:

1. the Linux account the member linked as their own (see
   [Your own Linux account](#own-linux-account) below); the terminal signs
   in to it with its password;
2. the member's isolation account under session isolation (see above); a
   member who needs one and has none is refused, as for agent sessions;
3. the **terminal account** set in Settings > Admin > Terminals, for
   everyone else;
4. otherwise the server's own account, with two exceptions. A server that
   runs as root refuses the terminal (`403 TERMINAL_ROOT`): a terminal never
   runs as root. A server whose account can use `sudo` without a password
   (checked with `sudo -n true`) is as powerful as root, so only the
   organization owner gets a terminal as it; everyone else is refused
   (`403 TERMINAL_SERVER_PRIVILEGED`). The one-command terminal follows the
   same rule.

The terminal account is a regular login account (not root, not a system
account below `UID_MIN`). ARK switches to it with non-interactive `sudo`,
like agent sessions, so the server account needs a sudoers entry for it and
the account needs write access to the project folders. A dedicated account
for terminals might be set up like this:

```bash
sudo useradd --create-home --shell /bin/bash ark-term
echo 'ark ALL=(ark-term) NOPASSWD: SETENV: /usr/bin/env' | sudo tee /etc/sudoers.d/ark-term   # "ark" = the server's account
sudo setfacl -R -m u:ark-term:rwX -m d:u:ark-term:rwX /srv/ark/projects
```

Terminal accounts are a Linux feature; on macOS and Windows the shell runs as
the server's account.

### Your own Linux account {#own-linux-account}

A member who has a login account on the server can open terminals as that
account: **Settings > Profile & account > Terminal Linux account**, enter
the account name and choose **Link**. ARK saves only the name. Each new
terminal then signs in to the account: the operating system asks for the
account's password inside the terminal, and the shell starts only when the
password is right. A wrong password closes the terminal. ARK never sees,
sends or stores the password; what is typed in the terminal is never
logged.

How the sign-in works: the terminal runs `su <account>`. `su` skips the
password when root calls it, so a server that runs as root first drops to
the unprivileged `nobody` account with `setpriv` (util-linux) and runs `su`
from there; `su` is setuid root and asks PAM for the password as it would
for any user. A server that does not run as root calls `su` directly, and
`su` asks it for the password too, even when the server account may use
`sudo`. Password policies of the server (PAM, `faillock`, expired
passwords) apply as for any other login. The shell starts in the project
folder, or in the account's home when the account cannot enter the folder;
the account needs its own access to the project files (for example a
shared group or an ACL as shown above). The terminal starts with only
`TERM`, `LANG`, `LC_*` and a standard `PATH` from the server; the login
shell sets up the rest. `su` and `setpriv` are part of every Ubuntu and
Debian installation; no `sshd` or sudoers entry is needed.

Rules:

- The account must exist on the server and be a regular login account:
  root, system accounts (UID below `UID_MIN`, 1000 by default, or
  `ARK_LINUX_UID_MIN`) and the account ARK runs as are refused.
- An account that another member already uses, as their own account or as
  an isolation account an admin assigned, waits for an organization admin:
  Settings > Admin > Terminals lists every member's account, with
  **Approve**, **Reject** and **Remove**.
- One sign-in at a time per member (`409 TERMINAL_SIGNIN_PENDING`). A
  sign-in that gets no password within 2 minutes is hung up.
- Five failed sign-ins within 15 minutes, by the member or to the account,
  pause sign-ins for the rest of that window (`429 TERMINAL_SIGNIN_LOCKED`).
  A member can change the linked account ten times an hour.
- The audit log records linking and unlinking
  (`personal.terminal_account.link`, `personal.terminal_account.unlink`),
  admin decisions (`org.terminal_account.approve`,
  `org.terminal_account.remove`), and every sign-in and failed sign-in
  (`terminal.signin`, `terminal.signin_failed`), never a password.

The terminal switch and the project admin rule above still apply. Linking
needs a server with sign-in on Linux; the API is
`GET`/`POST /api/personal/terminal-account` (`{account}`; an empty name
unlinks), and admins decide with
`POST /api/org/terminal {link: {username, account, approve}}`.

**Limits.** Each person may have 8 terminals, the server 64. A terminal
without an open window (closed tab, lost network) is hung up after 2 minutes;
reloading the page within that time reattaches and replays up to 1 MiB of
recent output. A terminal without input for 12 hours is hung up. Hanging up
sends `SIGHUP` to the shell's process group and `SIGKILL` 3 seconds later
(Windows: the whole process tree).

## Phone Pairing

Pairing creates a device session scoped to one project and the account that
issued the code. Its access cannot exceed the issuer's project permission.
A paired session cannot administer the organization, switch projects or access
personal provider credentials. See [mobile access](../guide/mobile.md) for pairing,
device revocation and transport details.

## Storage and Recovery

The organization database defaults to `runtime/org.sqlite3`, separately from
project folders. Override it with `ARK_ORG_DB`. Credential sealing uses the
private directory configured by `ARK_PRIVATE_DIR`, or an explicitly supplied
`ARK_ORG_SECRET_KEY`.

Back up the database and its sealing key together when preserving personal
credentials. Treat both as private server data. Project folders alone do not
contain the organization accounts or personal credentials.
