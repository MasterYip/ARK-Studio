# Task spaces: management, backup and migration

A **task space** is the folder that holds a project's work outside the code
repository: one folder per ARK task, with its scripts, notes, results,
downloads and outputs. ARK registers one task-space path for each device
(Settings › Setup), and agents put every task-related file under it (see
[Recommended agent working mode](../agents/working-mode.md#task-space)).

This page covers how to keep task spaces versioned and backed up, and how to
move them between folders and devices without breaking the links in ARK.

## In short

- **One git repo per project.** Every device that works on the project clones
  the same repo at its registered task-space path. Start the repo from the
  public template [`MasterYip/ark-taskspace-template`](https://github.com/MasterYip/ark-taskspace-template)
  (or start with a plain empty folder and adopt the template later).
- **Git keeps what people and agents write.** Downloads, environments, caches,
  weights, data arrays, media, archives and logs are ignored. A pre-commit hook
  refuses files over 5 MB (`max_mb` in `.taskspace`, adjustable) and obvious secrets.
- **Large files are backed up only when they matter.** They are listed in
  `LARGE_FILES.tsv`, and the important ones are copied to a store such as a NAS
  folder. Everything else gets at most a note on where it came from.
- **Paths in ARK are relative to the task space where possible.** A
  `task:<folder>/...` link opens the right absolute path on each device.
  Absolute paths, written with their device, still work.
- **Migrating** means moving files (git or a folder move), registering the new
  path, then letting `setup/relocate` rewrite the recorded paths.

## Layout

```text
<task space>/                         one per project per device, a clone of the project's repo
  20261208_T-0464-short-name/         one ARK task: YYYYMMDD_<task ID>-<name>
    README.md                         goal, protocol, state, results
    scripts/  notes/  results/        tracked by git
    artifacts/                        rebuildable outputs (ignored; artifacts/keep/ is tracked)
    downloads/  renders/  logs/       ignored
  archived/                           finished tasks, if you move them out of the way
  LARGE_FILES.tsv                     manifest of large files git does not hold
  tools/                              pre-commit hook and taskspace.py helper
  _template/                          skeleton for a new task folder
```

- A task folder name contains the task ID, which is unique in the project, so
  two devices never create the same folder. A task has one folder: retries
  and revisions reuse it.
- Folders of older agent-team tasks (`YYYYMMDD_<PREFIX>-<NAME>-<serial>`) keep
  their names.
- Do not rename task folders. Links in ARK point at them.

## One repository per project

The template repository holds:
- the ignore rules (`.gitignore`);
- line-ending rules for mixed Windows and Linux devices (`.gitattributes`);
- the pre-commit guard;
- the `tools/taskspace.py` helper;
- an empty `LARGE_FILES.tsv`;
- a task-folder skeleton (`_template/`).

Create the project's repo once, from the public template [`MasterYip/ark-taskspace-template`](https://github.com/MasterYip/ark-taskspace-template) (click **Use this template** on GitHub, or run `gh`), as a private repo named `<owner>/<project>-taskspace`:

```bash
gh repo create <owner>/<project>-taskspace --private --template MasterYip/ark-taskspace-template
```

Then connect each device's task space to it.

**A device whose task space folder is empty or new:**

```bash
git clone https://github.com/<owner>/<project>-taskspace.git <task space path>
cd <task space path> && sh tools/install-hooks.sh       # Windows: powershell -File tools\install-hooks.ps1
```

**A device whose task space already has folders:** connect it in place. No
files move, and no second copy is made.

```bash
cd <task space path>
git init -b main
git remote add origin https://github.com/<owner>/<project>-taskspace.git
git fetch origin
git reset origin/main               # take the template files; keeps your folders as untracked
git checkout -- .gitignore .gitattributes README.md LARGE_FILES.tsv tools _template
sh tools/install-hooks.sh
git add -A --dry-run | head        # what would be tracked
python tools/taskspace.py check     # large files not tracked and not in the manifest
git add -A && git commit -m "Import <device> task folders" && git push
```

Before the first commit:
- `git add -A --dry-run` lists what would be tracked.
- `taskspace.py check` lists large files that are neither tracked nor in the
  manifest.

Add ignore rules until only hand-written files are left. The `git checkout`
line puts the template's root files in place, so a root `README.md` of your
own is replaced; copy it aside first if you want to keep it.

### Backup copies

- **Primary copy:** the GitHub remote.
- **Second copy:** a bare mirror on the NAS, refreshed by a timer on a machine
  that mounts the NAS:

  ```bash
  git clone --mirror https://github.com/<owner>/<project>-taskspace.git /mnt/nas/<you>/taskspace-git/<project>.git
  git -C /mnt/nas/<you>/taskspace-git/<project>.git remote update --prune     # daily
  ```

- **Large files:** important ones are copied to the store named in the
  manifest (next section).

### Daily use

- Pull before starting work on the project.
- Commit a task folder with each progress step, and push before handing work
  over for review.
- Commit only the folders of tasks you work on. Another session's task folder
  belongs to that session.

## What git keeps

| Kept | Ignored by the template |
| --- | --- |
| scripts, configs, prompts, notes, reports, chosen figures, small results | `downloads/`, generated outputs under `artifacts/`, `renders/`, `logs/` |
| authored text under `artifacts/`: `.md`, `.py`, `.sh`, `.ps1`, `.ipynb`, `.tex`, `.bib` | environments and checkouts inside `artifacts/`: `.venv`, `site-packages`, `site/`, `ppa_condeval/`, `third_party/`, `test-runtime/` |
| `LARGE_FILES.tsv`, task `README.md` | environments and caches: `.venv`, `*-venv`, `node_modules`, `__pycache__`, `site-packages`, `.cache`, `wandb` |
| | weights: `*.safetensors`, `*.ckpt`, `*.pt`, `*.pth`, `*.bin`, `*.onnx` |
| | data: `*.npy`, `*.npz`, `*.zarr`, `*.h5`, `*.parquet`, `*.pkl` |
| | final productions: `*.ppt`, `*.pptx`, `*.vsdx`, `*.pma`, video and large figures go in `LARGE_FILES.tsv` |
| | per-run code snapshots such as `**/train/**/PDPlanner/`; vendored 3D assets (`*.stl`, `*.obj`, `*.glb`) and lockfiles |
| | video, audio, archives, installers and binaries, `*.log` |
| | secrets: `.env`, `*.key`, `*.pem`, names containing `token` or `secret` |

The pre-commit hook:
- refuses any staged file over `max_mb` in `.taskspace` (default 5 MB, also
  `ARK_TS_MAX_MB`); this is a guard, not a hard rule;
- refuses text that looks like an ARK agent token, a GitHub, OpenAI, Hugging
  Face or AWS key, or a private key.

`git commit --no-verify` bypasses it for a deliberate exception.

### What belongs in the repo: the agent check

The ignore rules are the default, not the decision. Before committing a task
folder, answer these for each file or group:

1. **Reproducible?** Can the task or result be rebuilt from the task-space repo
   plus the code-base repo (and the data named in `LARGE_FILES.tsv`)? If yes,
   leave the generated output out.
2. **Delivery saved?** Is the final delivery — a report, figure, video, talk
   deck or checkpoint — in git or in `LARGE_FILES.tsv`? If neither, put it
   there before anything else.
3. **Unique?** Is this hand-written knowledge (a protocol, note, decision
   record, analysis) that exists nowhere else? Keep it in git.
4. **Referenced?** Does a task `README.md`, an ARK task body or a report link
   to it? Keep the file, or its manifest row.
5. **Secret?** Does it hold a token, key or personal data? Never commit it; the
   pre-commit hook also refuses the obvious patterns.
6. **Large?** Over `max_mb`? Make it a manifest row, not a blob.

Apply this by judgement, not by extension. "Reproducible yes, delivery saved,
not unique" means leave it out; "unique and not saved" means put it in git or
the manifest. Record a deliberate exception in the task `README.md`.

## Large files

Most large files in a task space can be rebuilt: public models, datasets,
intermediate checkpoints, renders. They are not backed up. Only the ones that
matter, such as a final checkpoint, recorded real-world data or a delivered
video, are copied:

```bash
python tools/taskspace.py large add <path> --why "accepted model for the paper" --origin "train.py, run 3"
python tools/taskspace.py large add <path> --why "base model" --origin "HF Qwen/Qwen2.5-7B-Instruct" --not-important
python tools/taskspace.py large push        # copy important files to the store, check sha256
git add LARGE_FILES.tsv && git commit -m "T-0042: record final checkpoint"
```

| Command | Does |
| --- | --- |
| `large add PATH --why ... [--origin ...] [--not-important]` | records path, size, sha256 and reason |
| `large push [PATH ...]` | copies the important rows to the store and checks the copy |
| `large verify [PATH ...]` | checks that the store holds every important file intact |
| `large fetch [PATH ...]` | restores important files on another device; prints the origin of the others |
| `large list` | shows the manifest |
| `check` | tracked size, largest tracked files, large files missing from the manifest |

The **store** is set by `--store`, by `ARK_TS_LARGE_STORE`, or by a
`store = ...` line in `.taskspace`. It is either:
- a folder, local or mounted, such as `/mnt/nas/<you>/taskspace-large/<project>`;
- or `user@host:/path`, reached with `ssh` and `scp`, for a device that cannot
  mount the NAS.

## Paths in ARK

Unit bodies, attachments and setup locations record where files are. ARK
accepts two forms:

| Form | Example | Resolves |
| --- | --- | --- |
| Absolute, with its device (legacy, always valid) | `Resource paths (device a1b2c3d4e5f6 / workstation-1): [Task folder](file:///data/me/tasks/20261208_T-0464-x)` | only on the device named |
| Relative to the task space | `[Task folder](task:20261208_T-0464-x/)`, `task:20261208_T-0464-x/results/table.md?space=<id>` | on every device: ARK joins it to that device's registered task-space path when you click it |

- **Write both.** The working-mode rules ask for the absolute path with its
  device, and a `task:` link may be added beside it. `task:` links survive
  migrations and work on devices that cloned the repo later.
- **Clicking a `task:` link** shows the path on each of your devices that has
  the task space registered, and opens or copies the one on the current device.
- **Convert existing absolute paths** inside the task space to `task:` paths
  with `POST /api/agent/v1/setup/relocate {"logical": true}`. It is a dry run
  first, and can be undone (see below).
- **Planned, not yet available:** relative references for other registered
  resources, such as a path inside a repository or a storage location, resolved
  the same way. Until then, write those as absolute paths with their device.

## Migration

Every migration has two parts:
1. Move the files: with git, or with a folder move on one disk.
2. Update ARK: register the new path for the device, then rewrite the recorded
   paths.

ARK never moves files itself, and `relocate` never touches the disk.

### What `setup/relocate` changes

`POST /api/agent/v1/setup/relocate` (Settings › Setup › Devices has the same
tool; shell: `ark-server agent relocate`):

| Request | Effect |
| --- | --- |
| `{"from": "<old prefix>", "to": "<new prefix>"}` | dry run: lists every unit body, attachment link and setup location that would change |
| the same with `"apply": true` | writes them (unit bodies in one transaction) and returns a `relocation` id |
| `{"logical": true, "apply": true}` | turns absolute paths inside the task space into `task:` paths |
| `{"undo": "<relocation id>"}` | puts everything back |

It does not rewrite:
- fenced code blocks;
- comments;
- session records, including a past session's own task-folder note;
- anything outside the project.

Those stay as history.

### 1. New location on the same device

1. Close sessions that write to the task space.
2. Move the folder. On the same disk this is a rename: instant, and no extra
   space needed.
3. Register the new path for this device in Settings › Setup and confirm it.
   Agents do not confirm setup changes.
4. Rewrite the recorded paths: dry run `{"from": "<old>", "to": "<new>"}`, read
   the list, then repeat with `"apply": true`. Keep the relocation id.
5. Open a few task-folder links from ARK to check them. A git clone does not
   care where it lives, so no git step is needed.

### 2. Split a mixed folder into a project task space

An older agent-team folder may hold tasks of several projects. To give one
project its own task space on that device:

1. **List** the project's task folders: by task ID prefix, and by the ARK nodes
   that link to them (a relocate dry run per folder shows those nodes).
2. **Move** those folders into a new folder on the **same disk**, so each move
   is a rename. Leave the other projects' folders where they are.
3. **Compare** the file count and bytes of each moved folder before and after.
   Keep a `MOVED.md` list of the moved names in the old folder.
4. **Register** the new folder as the project's task space for this device,
   and confirm it.
5. **Relocate** the old prefix of every moved folder to the new folder, so
   other projects' links are not touched: one `{from, to}` pair per folder, or
   one for the whole prefix when only this project's folders are left there.
6. Connect the new folder to the project repo (see
   [One repository per project](#one-repository-per-project)), check, commit
   and push.

### 3. Move or share a task between devices

1. On the device that has it: commit the task folder and push. Run
   `taskspace.py large push` for important large files.
2. On the other device: `git pull`, then `taskspace.py large fetch <paths>`
   for the large files it needs.
3. `task:` links work on both devices at once. An absolute path written for
   the first device stays correct for that device. Add the second device's
   path beside it when the work continues there; it is not replaced.
4. To retire the first device's copy, run
   `relocate {"from": "<old abs>", "to": "<new abs>", "apply": true}` so ARK
   points at the new device. Then delete the old folder only after the new
   copy is checked.

### 4. Add a device to a project

1. Clone the project's task-space repo at the path you want.
2. Register that path for the device in Settings › Setup and confirm it.
3. Run `sh tools/install-hooks.sh` (Windows: `tools\install-hooks.ps1`).
4. Run `large fetch` only for the files this device needs.

### Checklist after any migration

- `GET /api/agent/v1/setup/paths` with `X-ARK-Host` shows the new task space
  on each device.
- A task's folder (`?unit=<UID>`) resolves to the new location.
- Links to moved folders open from ARK.
- `git status` is clean on every device.
- `git log origin/main` shows the import.
- `taskspace.py large verify` passes.

## See also

- [Shared project setup](../operations/multi-user-setup.md): registering paths per device, the setup API, `relocate`.
- [Recommended agent working mode](../agents/working-mode.md#task-space): where agents put files, Resource paths on task nodes.
- [Project export](project-export.md): backing up the project database itself.
