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
| `viewer` | Read access across the organization |

Project grants are `read`, `write` or `admin`. Effective access is the highest
permission granted by the organization role, a direct grant or a team grant.
Project lists and task-session records are filtered to the caller's access.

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
