// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, dependency-free model for generating one-line `install.sh` deployment
// commands for remote ARK servers and worker nodes (Settings → Project → Resources).

export const INSTALL_SCRIPT_URL = "https://masteryip.github.io/ark-studio-site/install.sh";
export const DOCS_BASE_URL = "https://masteryip.github.io/ark-studio-site/docs/";
export const DEPLOY_MODES = ["tunnel", "worker", "both", "server", "binary"];
export const TUNNEL_SCOPES = ["personal", "project", "org"];
export const INSTALL_SOURCES = ["server", "github"];

export const DEFAULT_DEPLOY_OPTIONS = Object.freeze({
  mode: "worker",
  installSource: "server",
  // General
  binDir: "",
  version: "",
  dryRun: false,
  noStart: false,
  singleLine: false,
  // Server
  instance: "main",
  root: "~/ark/projects",
  privateDir: "",
  host: "127.0.0.1",
  port: "8890",
  publicUrl: "",
  authUser: "admin",
  trustProxy: true,
  // Worker / Tunnel
  workerServer: "",
  workerToken: "",
  workerName: "",
  workerScope: "personal",
  workerDirs: ["/data/workspace"],
  workerReadOnly: false,
  workerNoExec: false,
  workerInsecure: false,
  workerSyncMs: "250",
});

/** POSIX single-quote escaping, keeping simple safe strings bare. */
export function shellQuote(value) {
  const s = String(value ?? "");
  if (!s) return "''";
  if (/^[A-Za-z0-9_./:@%+=,-]+$/.test(s)) return s;
  return `'${s.replaceAll("'", "'\\''")}'`;
}

export function slugifyInstance(raw) {
  return String(raw || "")
    .toLowerCase()
    .replace(/[^a-z0-9._-]+/g, "-")
    .replace(/^-+|-+$/g, "") || "default";
}

export function parseWorkerDirs(input) {
  if (Array.isArray(input)) {
    return input.map((d) => String(d || "").trim()).filter(Boolean);
  }
  return String(input || "")
    .split(/[\r\n,]+/)
    .map((d) => d.trim())
    .filter(Boolean);
}

export function normalizeDeployOptions(raw = {}, { origin = "" } = {}) {
  const src = raw && typeof raw === "object" ? raw : {};
  const mode = DEPLOY_MODES.includes(src.mode) ? src.mode : DEFAULT_DEPLOY_OPTIONS.mode;
  const installSource = INSTALL_SOURCES.includes(src.installSource)
    ? src.installSource
    : DEFAULT_DEPLOY_OPTIONS.installSource;
  const dirs = parseWorkerDirs(src.workerDirs ?? DEFAULT_DEPLOY_OPTIONS.workerDirs);
  const cleanOrigin = String(origin || "").replace(/\/+$/, "");
  const workerServer = String(src.workerServer ?? "").trim() || cleanOrigin;
  const portNum = Number.parseInt(String(src.port ?? DEFAULT_DEPLOY_OPTIONS.port), 10);
  const syncNum = Number.parseInt(String(src.workerSyncMs ?? DEFAULT_DEPLOY_OPTIONS.workerSyncMs), 10);
  return {
    mode,
    installSource,
    binDir: String(src.binDir || "").trim(),
    version: String(src.version || "").trim(),
    dryRun: Boolean(src.dryRun),
    noStart: Boolean(src.noStart),
    singleLine: Boolean(src.singleLine),
    instance: String(src.instance || DEFAULT_DEPLOY_OPTIONS.instance).trim() || "main",
    root: String(src.root || DEFAULT_DEPLOY_OPTIONS.root).trim() || "~/ark/projects",
    privateDir: String(src.privateDir || "").trim(),
    host: String(src.host || DEFAULT_DEPLOY_OPTIONS.host).trim() || "127.0.0.1",
    port: Number.isFinite(portNum) && portNum > 0 && portNum <= 65535 ? String(portNum) : "8890",
    publicUrl: String(src.publicUrl || "").trim().replace(/\/+$/, ""),
    authUser: String(src.authUser || DEFAULT_DEPLOY_OPTIONS.authUser).trim() || "admin",
    trustProxy: src.trustProxy !== undefined ? Boolean(src.trustProxy) : true,
    workerServer: workerServer.replace(/\/+$/, ""),
    workerToken: String(src.workerToken || "").trim(),
    workerName: String(src.workerName || "").trim(),
    workerScope: TUNNEL_SCOPES.includes(src.workerScope) ? src.workerScope : "personal",
    workerDirs: dirs.length ? dirs : [],
    workerReadOnly: Boolean(src.workerReadOnly),
    workerNoExec: Boolean(src.workerNoExec),
    workerInsecure: Boolean(src.workerInsecure),
    workerSyncMs: Number.isFinite(syncNum) && syncNum >= 50 ? String(syncNum) : "250",
  };
}

function isRemoteHttpUrl(url) {
  const clean = String(url || "").trim().replace(/\/+$/, "");
  return Boolean(
    clean
    && /^https?:\/\//i.test(clean)
    && !/^https?:\/\/(127\.0\.0\.1|localhost|\[::1\])(?::|\/|$)/i.test(clean),
  );
}

export function resolveInstallScriptUrl(origin = "", explicit = "", { installSource = "server", workerServer = "" } = {}) {
  if (explicit) return explicit;
  if (installSource === "github") return INSTALL_SCRIPT_URL;
  const cleanWorker = String(workerServer || "").trim().replace(/\/+$/, "");
  const cleanOrigin = String(origin || "").trim().replace(/\/+$/, "");
  if (isRemoteHttpUrl(cleanOrigin)) return `${cleanOrigin}/install.sh`;
  if (isRemoteHttpUrl(cleanWorker)) return `${cleanWorker}/install.sh`;
  return INSTALL_SCRIPT_URL;
}

/**
 * Builds the copy-pasteable `curl -fsSL ... | bash -s -- ...` command for the
 * selected options. Returns `{ command, args, warnings, docsAnchor }`.
 */
export function buildDeployCommand(rawOptions, { origin = "", scriptUrl = "" } = {}) {
  const opts = normalizeDeployOptions(rawOptions, { origin });
  const warnings = [];
  const cleanOrigin = String(origin || "").trim().replace(/\/+$/, "");
  const useGitHub = opts.installSource === "github";
  const serverBase = !useGitHub
    ? (isRemoteHttpUrl(cleanOrigin)
      ? cleanOrigin
      : ((opts.mode === "worker" || opts.mode === "both") && isRemoteHttpUrl(opts.workerServer)
        ? opts.workerServer
        : (isRemoteHttpUrl(opts.publicUrl) ? opts.publicUrl : "")))
    : "";
  const resolvedScript = resolveInstallScriptUrl(
    origin,
    scriptUrl,
    { installSource: opts.installSource, workerServer: serverBase },
  );

  if (opts.mode === "tunnel") {
    const targetServer = opts.workerServer || opts.publicUrl || "https://ark.example.com";
    if (!opts.workerServer && !opts.publicUrl) warnings.push("missing_server");
    const flags = [`--server ${shellQuote(targetServer)}`];
    if (opts.workerToken) {
      flags.push(`--token ${shellQuote(opts.workerToken)}`);
    } else {
      warnings.push("missing_token");
      flags.push('--token "$ARK_TOKEN"');
    }
    if (opts.workerName) flags.push(`--name ${shellQuote(opts.workerName)}`);
    if (opts.workerScope && opts.workerScope !== "personal") flags.push(`--scope ${shellQuote(opts.workerScope)}`);
    if (opts.workerReadOnly) flags.push("--read-only");
    if (opts.workerNoExec) flags.push("--no-exec");
    if (opts.workerInsecure) flags.push("--insecure");
    const head = "ark-server tunnel";
    const command = opts.singleLine ? `${head} ${flags.join(" ")}` : `${head} \\\n  ${flags.join(" \\\n  ")}`;
    return { command, args: flags, warnings, docsAnchor: "#remote-worker" };
  }

  if (opts.mode === "binary" && !opts.binDir && !opts.version && !opts.dryRun && (useGitHub || !serverBase)) {
    return {
      command: `curl -fsSL ${shellQuote(resolvedScript)} | bash`,
      args: [],
      warnings,
      docsAnchor: "#server-setup",
    };
  }

  if (!useGitHub && !serverBase && cleanOrigin) {
    warnings.push("localhost_source");
  }

  const lines = [`curl -fsSL ${shellQuote(resolvedScript)} | bash -s --`];
  const flagGroups = [];
  const pushFlag = (flag, val = null, { rawVal = false } = {}) => {
    if (val === null) {
      flagGroups.push(flag);
    } else {
      flagGroups.push(`${flag} ${rawVal ? val : shellQuote(val)}`);
    }
  };

  pushFlag("--mode", opts.mode);
  if (useGitHub) {
    if (opts.mode === "worker" || opts.mode === "both") {
      pushFlag("--from-github");
    }
  } else if (serverBase && (opts.mode === "server" || opts.mode === "binary")) {
    pushFlag("--download-from", serverBase);
  }
  if (opts.version && opts.version !== "latest") pushFlag("--version", opts.version);
  if (opts.binDir) pushFlag("--bin-dir", opts.binDir);

  if (opts.mode === "server" || opts.mode === "both") {
    if (opts.instance && opts.instance !== "main") pushFlag("--instance", opts.instance);
    if (opts.host && opts.host !== "127.0.0.1") pushFlag("--host", opts.host);
    pushFlag("--port", opts.port);
    if (opts.root && opts.root !== "~/ark/projects") pushFlag("--root", opts.root);
    if (opts.privateDir) pushFlag("--private-dir", opts.privateDir);
    if (opts.publicUrl) pushFlag("--public-url", opts.publicUrl);
    if (opts.authUser && opts.authUser !== "admin") pushFlag("--auth-user", opts.authUser);
    if (!opts.trustProxy) pushFlag("--no-trust-proxy");
  }

  if (opts.mode === "worker" || opts.mode === "both") {
    const targetServer = opts.workerServer || opts.publicUrl || "https://ark.example.com";
    if (!opts.workerServer && !opts.publicUrl) warnings.push("missing_server");
    pushFlag("--worker-server", targetServer);

    if (opts.workerToken) {
      pushFlag("--worker-token", opts.workerToken);
    } else {
      warnings.push("missing_token");
      pushFlag("--worker-token", '"$ARK_TOKEN"', { rawVal: true });
    }

    const dirs = opts.workerDirs.length ? opts.workerDirs : ["/path/to/workspace"];
    if (!opts.workerDirs.length) warnings.push("missing_dir");
    if (dirs.some((d) => d === "/")) warnings.push("root_dir");
    for (const d of dirs) {
      pushFlag("--worker-dir", d);
    }
    if (opts.workerName) pushFlag("--worker-name", opts.workerName);
    if (opts.workerReadOnly) pushFlag("--worker-read-only");
    if (opts.workerNoExec) pushFlag("--worker-no-exec");
    if (opts.workerInsecure) pushFlag("--worker-insecure");
    if (opts.workerSyncMs && opts.workerSyncMs !== "250") pushFlag("--worker-sync-ms", opts.workerSyncMs);
  }

  if (opts.noStart) pushFlag("--no-start");
  if (opts.dryRun) pushFlag("--dry-run");

  const command = opts.singleLine
    ? `${lines[0]} ${flagGroups.join(" ")}`
    : `${lines[0]} \\\n  ${flagGroups.join(" \\\n  ")}`;

  const docsAnchor = opts.mode === "worker" ? "#remote-worker" : "#server-setup";
  return { command, args: flagGroups, warnings, docsAnchor };
}

/** Builds matching post-install status/log verification commands. */
export function buildVerifyCommands(rawOptions, { origin = "" } = {}) {
  const opts = normalizeDeployOptions(rawOptions, { origin });
  const out = [];
  if (opts.mode === "server" || opts.mode === "both") {
    const inst = slugifyInstance(opts.instance || "main");
    out.push(`curl -s http://${opts.host}:${opts.port}/api/health`);
    out.push(`journalctl --user -u ark-server@${inst} -f`);
  }
  if (opts.mode === "worker" || opts.mode === "both") {
    out.push('systemctl --user list-units "ark-worker@*"');
    const base = slugifyInstance(opts.workerName || "my-node");
    const unit = opts.workerDirs.length > 1
      ? `${base}-${slugifyInstance(opts.workerDirs[0].split(/[\\/]/).filter(Boolean).pop() || "1")}`
      : base;
    out.push(`journalctl --user -u ark-worker@${unit} -f`);
  }
  if (opts.mode === "tunnel") {
    out.push("ark-server device list");
  }
  if (opts.mode === "binary") {
    out.push("~/.local/bin/ark-server version");
    out.push("~/.local/bin/ark-worker --help");
  }
  return out;
}

const STORAGE_PREFIX = "ark.deployCmd.v1:";

/** Persist non-secret draft fields per project (never saves workerToken). */
export function saveDeployDraft(storage, projectId, opts) {
  if (!storage?.setItem) return;
  const key = `${STORAGE_PREFIX}${projectId || "global"}`;
  const safe = { ...opts };
  delete safe.workerToken;
  try {
    storage.setItem(key, JSON.stringify(safe));
  } catch { /* ignore quota / private mode */ }
}

/** Build the default SSH-equivalent `ark-server tunnel` connect command (no --dir needed). */
export function tunnelConnectCommand(origin, token = "", { scope = "personal", name = "MyDevice" } = {}) {
  const base = String(origin || "https://ark.example.com").replace(/\/+$/, "");
  const tokArg = token ? `"${token}"` : '"$ARK_TOKEN"';
  const scopeArg = scope && scope !== "personal" ? ` --scope ${scope}` : "";
  return `ark-server tunnel --server ${base} --token ${tokArg} --name ${name}${scopeArg}`; // i18n-ignore: CLI command template
}

/** Normalize a preferred_devices list into unique trimmed IDs. */
export function normalizePreferredDevices(raw) {
  const arr = Array.isArray(raw) ? raw : (typeof raw === "string" ? raw.split(",") : []);
  const seen = new Set();
  const out = [];
  for (const item of arr) {
    const id = String(item || "").trim();
    if (id && !seen.has(id)) {
      seen.add(id);
      out.push(id);
    }
  }
  return out;
}

/**
 * Filter remote-computer dropdown options so stale offline entries do not clutter
 * the picker unless a session is currently bound to that device ID (T-1067).
 */
export function visibleWorkerOptions(workers, activeWorkerId = "") {
  const list = Array.isArray(workers) ? workers : [];
  const keep = String(activeWorkerId || "").trim();
  return list.filter((w) => w && (w.online || (keep && w.id === keep)));
}

export function loadDeployDraft(storage, projectId) {
  if (!storage?.getItem) return {};
  const key = `${STORAGE_PREFIX}${projectId || "global"}`;
  try {
    const parsed = JSON.parse(storage.getItem(key) || "{}") || {};
    if (parsed && typeof parsed === "object") {
      delete parsed.workerToken;
      return parsed;
    }
  } catch { /* ignore corrupt JSON */ }
  return {};
}
