# Inbox push API

Other tools can send things to a person's ARK Inbox: a card from InfoHub, a chat message, a link from a script. An Inbox item is not part of any project yet. The ARK Assistant proposes a project for each item, and optionally a parent node, a line and an agent. The person then accepts, edits or rejects the proposal in ARK. Accepting creates the node in the chosen project, with a link back to the source.

This page is for the developers of such tools. People use the Inbox from the Inbox button in the ARK top bar.

## Model

- **Personal Inbox.** Each account has one Inbox that is not tied to a project. Items sent without a project land here and the Assistant sorts them.
- **Project inbox.** A sender that already knows the project sets `project` on the item, or the person creates a token that sends to one project. Those items still appear in the person's Inbox, but they can only be filed into that project. The Assistant then proposes only a parent and a line.
- **Statuses.** An item is `pending` (new), `proposed` (the Assistant suggested where it goes), `filed` (a node was created) or `rejected`.

## Credential: Inbox push token

Create a push token in ARK under **Settings › Agent access › Inbox push tokens**. Give it a label such as `InfoHub` and choose where it sends: your Inbox, or one project you can write. The token starts with `arki_`. It is shown once and only its hash is stored.

A push token can:

- create Inbox items for its account (`POST /api/inbox/v1/items`);
- read the status of items it created itself (`GET /api/inbox/v1/items/{id}`);
- check that it works (`GET /api/inbox/v1/ping`).

It cannot do anything else. It is not an agent token: every other route answers as if no token was sent. It cannot read projects, nodes or other items, and it cannot file, edit or delete anything. Revoking it in Settings takes effect at once.

Send it as `Authorization: Bearer arki_…`. Keep it out of logs, URLs and command lines.

## Endpoints

Base URL: the ARK server, for example `https://ark.example.com`.

### `GET /api/inbox/v1/ping`

```json
{"ok": true, "label": "InfoHub", "user": "ana", "project": null,
 "limits": {"per_minute": 30, "per_day": 1000, "max_body_bytes": 65536, "max_title": 200, "max_body": 20000}}
```

### `POST /api/inbox/v1/items`

The body is a JSON object, 64 KB at most.

| Field | Type | Notes |
|---|---|---|
| `title` | string, required | 200 characters at most; whitespace is folded |
| `body` | string | Markdown, 20 000 characters at most |
| `kind` | string | `task`, `idea`, `note`, `question`, `event`, `decision`, `link`, `resource`. `todo` is read as `task` and `topic` as `idea`. Default `note` |
| `source` | string | Where it comes from: `infohub`, `wechat`, `feishu`, …; 40 characters at most, default `api` |
| `source_ref` | string | The sender's stable id for the thing, for example `unit:42`; 300 characters at most |
| `source_url` | string | An `http(s)` link back to the original; 1000 characters at most |
| `channel` | string | Chat or group name; 200 characters at most |
| `sender` | string | Display name of the original author; 120 characters at most |
| `due_at` | string or null | ISO 8601 date or date-time; only the date is kept |
| `tags` | array of strings | 10 at most, 60 characters each; kept with the item |
| `project` | string | Optional ARK project id. Omit it to use the personal Inbox |
| `idempotency_key` | string | 200 characters at most; see below |
| `meta` | object | Small extra data, 4 KB at most |

Reply `201 Created`:

```json
{"ok": true, "id": "inb_3f9a0c1d2e4b5a6c", "status": "pending", "duplicate": false,
 "received_at": "2026-11-28T09:12:03+00:00",
 "status_url": "/api/inbox/v1/items/inb_3f9a0c1d2e4b5a6c", "web_url": "/?inbox=inb_3f9a0c1d2e4b5a6c"}
```

`web_url` opens the item in the ARK web app. Prefix both URLs with the base URL.

### `GET /api/inbox/v1/items/{id}`

The status of an item the same token created. Any other token gets `404`.

```json
{"ok": true, "id": "inb_3f9a0c1d2e4b5a6c", "status": "filed", "title": "Read the LIO-SAM paper",
 "received_at": "…", "updated_at": "…", "status_url": "/api/inbox/v1/items/inb_3f9a0c1d2e4b5a6c"}
```

## Idempotency

Send the same item twice with the same `idempotency_key` (per account), and ARK returns the first item with `200 OK` and `"duplicate": true` instead of creating a second one. The fields of the second request are ignored. If there is no `idempotency_key`, `source` + `source_ref` is used as the key. Retries after a timeout must reuse the key.

Recommended keys: `infohub-unit-<unit id>` for a card, `infohub-msg-<message id>` for a chat message.

## Errors and limits

Errors have this shape:

```json
{"ok": false, "error": {"status": 429, "code": "INBOX_RATE_LIMITED", "message": "Too many items in the last minute. …"}}
```

| Status | Code | Meaning | Retry? |
|---|---|---|---|
| 400 | `INBOX_INVALID` | A field is missing, too long or of the wrong type | No |
| 401 | `INBOX_TOKEN_INVALID` | Missing, unknown or revoked token | No |
| 403 | `INBOX_PROJECT_FORBIDDEN` | The account cannot add to that project | No |
| 404 | `INBOX_NOT_FOUND` | Unknown item, item of another token, or unknown path | No |
| 405 | `INBOX_METHOD` | Wrong method | No |
| 413 | `INBOX_TOO_LARGE` | Body over 64 KB | No |
| 422 | `INBOX_SECRET_REFUSED` | The text looks like it contains a credential (API key, token, password, private key). Remove it; tell the person | No |
| 429 | `INBOX_RATE_LIMITED` | Over 30 items per minute or 1000 per day per token, or too many failed token attempts from this address | Yes, after `Retry-After` seconds |
| 5xx | | Server error | Yes, with backoff |

Retry only on 429, 5xx and network errors, with the same `idempotency_key`.

## Examples

curl, with the token in an environment variable:

```sh
curl -sS https://ark.example.com/api/inbox/v1/items \
  -H "Authorization: Bearer $ARK_INBOX_TOKEN" -H "Content-Type: application/json" \
  -d '{"title": "Read the LIO-SAM paper", "kind": "task", "source": "infohub",
       "source_url": "https://infohub.example.com/unit/42", "channel": "Lab group",
       "idempotency_key": "infohub-unit-42"}'
```

Python (standard library):

```python
import json, os, time, urllib.request, urllib.error

BASE = "https://ark.example.com"
TOKEN = os.environ["ARK_INBOX_TOKEN"]

def push(item, tries=4):
    data = json.dumps(item).encode()
    for attempt in range(tries):
        req = urllib.request.Request(BASE + "/api/inbox/v1/items", data=data, method="POST",
                                     headers={"Authorization": "Bearer " + TOKEN,
                                              "Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(req, timeout=15) as resp:
                return json.load(resp)          # {"id": ..., "duplicate": ...}
        except urllib.error.HTTPError as e:
            if e.code == 429 or e.code >= 500:
                time.sleep(int(e.headers.get("Retry-After") or 2 ** attempt))
                continue
            err = json.load(e).get("error", {})
            raise RuntimeError(f"{e.code} {err.get('code')}: {err.get('message')}")
        except urllib.error.URLError:
            time.sleep(2 ** attempt)
    raise RuntimeError("ARK did not answer")

push({"title": "Read the LIO-SAM paper", "kind": "task", "source": "infohub",
      "source_url": "https://infohub.example.com/unit/42", "idempotency_key": "infohub-unit-42"})
```

## What happens in ARK

1. The item arrives in the person's Inbox, and the Inbox button shows a count right away on every open ARK page. The count is coloured while items are unread and grey once every open item was read but some are not filed or rejected yet. An item counts as read once it was on screen in the Inbox; **Mark unread** brings it back.
2. About 20 seconds later, the Assistant reads the item and the projects the person can write: their names, open lines and recent topics. It may search those projects, then proposes a project, a parent node, a line tag, a node type, a title, an agent (none, any of the person's agents, or the agents of one token) and a confidence. The item text is treated as data, not as instructions. ARK keeps a proposal only if it names a project the person can write, and a parent and line from that project. Without an Assistant model, ARK proposes the project whose name and topics share the most words with the item.
3. The Assistant can mark a personal item unrelated to all projects. The person can reject these items together or edit one to choose a project. New accounts start with automatic filing enabled at 0.80 confidence. Existing accounts retain their previous settings. Creating a new research line or session requires confirmation, as does filing a word match.
4. Accepting creates the node in the project with `origin: inbox`, the source link as `source_ref`, "via Inbox (InfoHub)" as source title and a short source line in the body, linked `part_of` its parent. If an agent was chosen, ARK sends that agent a message about the new node. The item becomes `filed`, and the status endpoint shows it.

The built-in scheduled task **整理 Inbox** (Settings › Scheduled tasks) sorts the Inbox of the admin who saved it again on a schedule, with the project's Assistant key like every scheduled task (see [Scheduled Assistant tasks](external-agent.md#scheduled-assistant-tasks)). Pending items are also retried about every ten minutes.

## Mapping InfoHub cards and messages

| InfoHub | Inbox item |
|---|---|
| unit title | `title` |
| unit summary, then up to 8 evidence messages as a quoted list | `body` |
| unit kind `todo` / `topic` / `event` / `decision` / `question` / `resource` | `kind` `task` / `idea` / `event` / `decision` / `question` / `resource` |
| unit kind `announcement` / `digest` / `note` | `kind` `note` |
| due date (event start time for events) | `due_at` |
| link to the unit in InfoHub, else the original message link | `source_url` |
| chat or group name | `channel` |
| first sender's display name | `sender` |
| unit tags | `tags` |
| `infohub-unit-<unit id>` | `idempotency_key`, and `source_ref` `unit:<id>` |
| an `@ARK` message: the text after `@ARK`, plus the quoted message if any | `title` (first line) and `body`, `source` `wechat` or `feishu`, key `infohub-msg-<message id>` |

## Recommended flows for chat tools

- **Right-click a card, then "Push to ARK".** The tool sends the card, shows "pushed", "already pushed" or the error, and stores the item id and status URL with the card.
- **"@ARK" in a chat.** Handle it like "@infohub": accept the command only when the sender's account id is the bound user's own id (compare ids, never display names), and ignore and log it from anyone else. The tool keeps that binding and the push token. ARK never sees or trusts a chat sender id: the push token alone decides whose Inbox the item goes to.
