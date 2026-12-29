// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Cordis-style reversible plugin microkernel (T-0289 / P1.1, Decision D-0121).
//
// Every extension point a plugin registers (commands, menus, keybindings,
// statusBar items, slots, views, view containers, configuration schemas,
// DOM/event listeners, and side effects) lives inside a `PluginScope`.
// Calling `scope.dispose()` reverses every registration and effect in LIFO
// order with zero residue and fires a single debounced change notification.
//
// Pure & DOM-free so Node's test runner can import it directly.

export const PLUGIN_CONFIG_PREFIX = "ark.pluginConfig.";
export const PLUGIN_REGISTRY_CHANGED = "ark:plugin-registry-changed";

// ------------------------------------------------ safe `when` evaluator
// Recursive-descent expression evaluator (NO eval / NO new Function).
// Grammar (lowest to highest precedence):
//   expr     := orExpr
//   orExpr   := andExpr ( '||' andExpr )*
//   andExpr  := cmpExpr ( '&&' cmpExpr )*
//   cmpExpr  := unary ( ('==' | '!=' | 'in') unary )?
//   unary    := '!' unary | primary
//   primary  := '(' expr ')' | arrayLit | literal | dottedIdent
//
// Returns true for empty/whitespace expressions; returns false on syntax errors.

function tokenizeWhen(source) {
  const tokens = [];
  const src = String(source || "");
  let i = 0;
  const len = src.length;
  while (i < len) {
    const ch = src[i];
    if (ch === " " || ch === "\t" || ch === "\n" || ch === "\r") { i += 1; continue; }
    if (ch === "(" || ch === ")" || ch === "[" || ch === "]" || ch === ",") {
      tokens.push({ type: ch, value: ch });
      i += 1;
      continue;
    }
    if (ch === "&" && src[i + 1] === "&") { tokens.push({ type: "&&", value: "&&" }); i += 2; continue; }
    if (ch === "|" && src[i + 1] === "|") { tokens.push({ type: "||", value: "||" }); i += 2; continue; }
    if (ch === "=" && src[i + 1] === "=") {
      i += src[i + 2] === "=" ? 3 : 2;
      tokens.push({ type: "==", value: "==" });
      continue;
    }
    if (ch === "!" && src[i + 1] === "=") {
      i += src[i + 2] === "=" ? 3 : 2;
      tokens.push({ type: "!=", value: "!=" });
      continue;
    }
    if (ch === "!") { tokens.push({ type: "!", value: "!" }); i += 1; continue; }
    if (ch === "'" || ch === '"') {
      const quote = ch;
      i += 1;
      let out = "";
      let closed = false;
      while (i < len) {
        const c = src[i];
        if (c === "\\" && i + 1 < len) {
          out += src[i + 1];
          i += 2;
          continue;
        }
        if (c === quote) { i += 1; closed = true; break; }
        out += c;
        i += 1;
      }
      if (!closed) return null;
      tokens.push({ type: "lit", value: out });
      continue;
    }
    // Numbers (optional leading minus when not immediately after a value)
    if ((ch >= "0" && ch <= "9") || (ch === "-" && src[i + 1] >= "0" && src[i + 1] <= "9")) {
      let start = i;
      if (ch === "-") i += 1;
      while (i < len && ((src[i] >= "0" && src[i] <= "9") || src[i] === ".")) i += 1;
      const num = Number(src.slice(start, i));
      if (!Number.isFinite(num)) return null;
      tokens.push({ type: "lit", value: num });
      continue;
    }
    // Identifiers / keywords / dotted paths (e.g. unit.type, inspectorOpen)
    if ((ch >= "a" && ch <= "z") || (ch >= "A" && ch <= "Z") || ch === "_" || ch === "$") {
      let start = i;
      while (i < len) {
        const c = src[i];
        if ((c >= "a" && c <= "z") || (c >= "A" && c <= "Z") || (c >= "0" && c <= "9")
          || c === "_" || c === "$" || c === "." || c === "-" || c === ":") {
          i += 1;
        } else break;
      }
      const word = src.slice(start, i);
      if (word === "true") tokens.push({ type: "lit", value: true });
      else if (word === "false") tokens.push({ type: "lit", value: false });
      else if (word === "null") tokens.push({ type: "lit", value: null });
      else if (word === "undefined") tokens.push({ type: "lit", value: undefined });
      else if (word === "in") tokens.push({ type: "in", value: "in" });
      else tokens.push({ type: "ident", value: word });
      continue;
    }
    return null;
  }
  return tokens;
}

function lookupPath(context, path) {
  if (!context || typeof context !== "object") return undefined;
  if (Object.prototype.hasOwnProperty.call(context, path)) return context[path];
  const parts = String(path).split(".");
  let cur = context;
  for (const part of parts) {
    if (cur == null || typeof cur !== "object") return undefined;
    if (part === "__proto__" || part === "constructor" || part === "prototype") return undefined;
    if (!Object.prototype.hasOwnProperty.call(cur, part)) return undefined;
    cur = cur[part];
  }
  return cur;
}

function evalInOperator(left, right) {
  if (Array.isArray(right)) return right.includes(left);
  if (right instanceof Set) return right.has(left);
  if (typeof right === "string") return right.includes(String(left ?? ""));
  if (right && typeof right === "object") {
    const key = String(left ?? "");
    if (key === "__proto__" || key === "constructor" || key === "prototype") return false;
    return Object.prototype.hasOwnProperty.call(right, key);
  }
  return false;
}

export function evaluateWhen(expr, context = {}) {
  if (expr === undefined || expr === null) return true;
  const trimmed = String(expr).trim();
  if (!trimmed) return true;
  if (trimmed.length > 500) return false;
  const tokens = tokenizeWhen(trimmed);
  if (!tokens || !tokens.length) return false;
  let pos = 0;
  let failed = false;
  const peek = () => tokens[pos] || null;
  const take = () => tokens[pos++] || null;

  function parseOr() {
    let left = parseAnd();
    while (!failed && peek()?.type === "||") {
      take();
      const right = parseAnd();
      left = Boolean(left) || Boolean(right);
    }
    return left;
  }

  function parseAnd() {
    let left = parseCmp();
    while (!failed && peek()?.type === "&&") {
      take();
      const right = parseCmp();
      left = Boolean(left) && Boolean(right);
    }
    return left;
  }

  function parseCmp() {
    const left = parseUnary();
    const next = peek();
    if (!failed && next && (next.type === "==" || next.type === "!=" || next.type === "in")) {
      take();
      const right = parseUnary();
      if (next.type === "==") return left === right;
      if (next.type === "!=") return left !== right;
      return evalInOperator(left, right);
    }
    return left;
  }

  function parseUnary() {
    if (peek()?.type === "!") {
      take();
      return !parseUnary();
    }
    return parsePrimary();
  }

  function parsePrimary() {
    const tok = peek();
    if (!tok) { failed = true; return false; }
    if (tok.type === "(") {
      take();
      const val = parseOr();
      if (peek()?.type !== ")") { failed = true; return false; }
      take();
      return val;
    }
    if (tok.type === "[") {
      take();
      const list = [];
      while (!failed && peek() && peek().type !== "]") {
        list.push(parseOr());
        if (peek()?.type === ",") take();
        else break;
      }
      if (peek()?.type !== "]") { failed = true; return false; }
      take();
      return list;
    }
    if (tok.type === "lit") { take(); return tok.value; }
    if (tok.type === "ident") { take(); return lookupPath(context, tok.value); }
    failed = true;
    return false;
  }

  const result = parseOr();
  if (failed || pos !== tokens.length) return false;
  return Boolean(result);
}

// ------------------------------------------------ keybinding helpers

export function parseKeybinding(combo) {
  const parts = String(combo || "").split("+").map((p) => p.trim()).filter(Boolean);
  if (!parts.length) return null;
  const spec = { ctrl: false, meta: false, alt: false, shift: false, key: "" };
  for (let i = 0; i < parts.length; i += 1) {
    const low = parts[i].toLowerCase();
    if (i < parts.length - 1) {
      if (low === "ctrl" || low === "control") spec.ctrl = true;
      else if (low === "cmd" || low === "meta" || low === "super" || low === "mod") spec.meta = true;
      else if (low === "alt" || low === "option") spec.alt = true;
      else if (low === "shift") spec.shift = true;
      else return null;
    } else {
      spec.key = low;
    }
  }
  return spec.key ? spec : null;
}

export function hasModifierShortcut(combo) {
  const spec = parseKeybinding(combo);
  return Boolean(spec && (spec.ctrl || spec.meta || spec.alt));
}

export function matchesKeybinding(event, binding, { isMac = false } = {}) {
  if (!event || !binding) return false;
  const raw = isMac && binding.mac ? binding.mac : binding.key;
  const spec = parseKeybinding(raw);
  if (!spec) return false;
  if (Boolean(event.ctrlKey) !== spec.ctrl) return false;
  if (Boolean(event.metaKey) !== spec.meta) return false;
  if (Boolean(event.altKey) !== spec.alt) return false;
  if (Boolean(event.shiftKey) !== spec.shift) return false;
  const evKey = String(event.key || "").toLowerCase();
  const evCode = String(event.code || "").toLowerCase();
  if (evKey === spec.key) return true;
  if (spec.key.length === 1 && evCode === `key${spec.key}`) return true;
  if (spec.key === "esc" && evKey === "escape") return true;
  if (spec.key === "space" && (evKey === " " || evCode === "space")) return true;
  return false;
}

// ------------------------------------------------ plugin configuration store

export function pluginConfigStorageKey(pluginId) {
  return `${PLUGIN_CONFIG_PREFIX}${String(pluginId || "")}`;
}

export function coerceConfigValue(prop, raw) {
  if (!prop || typeof prop !== "object") return raw;
  if (raw === undefined || raw === null) return prop.default;
  if (prop.type === "boolean") {
    if (typeof raw === "boolean") return raw;
    if (raw === "true" || raw === "1") return true;
    if (raw === "false" || raw === "0") return false;
    return Boolean(prop.default);
  }
  if (prop.type === "number") {
    const n = Number(raw);
    return Number.isFinite(n) ? n : (typeof prop.default === "number" ? prop.default : 0);
  }
  if (prop.type === "enum") {
    const s = String(raw);
    const list = Array.isArray(prop.enum) ? prop.enum : [];
    if (list.includes(s)) return s;
    return prop.default !== undefined ? prop.default : (list[0] ?? "");
  }
  return String(raw);
}

function defaultStorage() {
  try { return globalThis.localStorage || null; } catch { return null; }
}

export function loadPluginConfig(pluginId, schema = null, storage = defaultStorage()) {
  const result = {};
  const props = schema?.properties && typeof schema.properties === "object" ? schema.properties : {};
  for (const [k, prop] of Object.entries(props)) {
    if (prop.default !== undefined) result[k] = prop.default;
  }
  if (!storage || !pluginId) return result;
  try {
    const raw = storage.getItem(pluginConfigStorageKey(pluginId));
    if (!raw) return result;
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return result;
    for (const [k, val] of Object.entries(parsed)) {
      result[k] = props[k] ? coerceConfigValue(props[k], val) : val;
    }
  } catch { /* ignore corrupted storage */ }
  return result;
}

export function getPluginConfigValue(pluginId, key, schema = null, storage = defaultStorage()) {
  const all = loadPluginConfig(pluginId, schema, storage);
  if (!key) return all;
  return Object.prototype.hasOwnProperty.call(all, key) ? all[key] : undefined;
}

export function setPluginConfigValue(pluginId, key, value, schema = null, storage = defaultStorage()) {
  if (!pluginId || !key) return null;
  const props = schema?.properties && typeof schema.properties === "object" ? schema.properties : {};
  const coerced = props[key] ? coerceConfigValue(props[key], value) : value;
  const current = loadPluginConfig(pluginId, schema, storage);
  current[key] = coerced;
  if (storage) {
    try { storage.setItem(pluginConfigStorageKey(pluginId), JSON.stringify(current)); } catch { /* ignore */ }
  }
  return coerced;
}

export function clearPluginConfig(pluginId, storage = defaultStorage()) {
  if (!pluginId || !storage) return;
  try { storage.removeItem(pluginConfigStorageKey(pluginId)); } catch { /* ignore */ }
}

// ------------------------------------------------ Cordis microkernel registry

export function createPluginRegistry({ schedule = null } = {}) {
  let seq = 0;
  const commands = new Map();        // id -> entry
  const menus = new Map();           // uid -> entry
  const keybindings = new Map();     // uid -> entry
  const statusBar = new Map();       // fullKey (pluginId:id) -> entry
  const slots = new Map();           // uid -> entry
  const navTabs = new Map();         // uid -> entry
  const homeWidgets = new Map();     // uid -> entry
  const views = new Map();           // uid -> entry
  const viewsContainers = new Map(); // uid -> entry
  const configs = new Map();         // pluginId -> config schema
  const scopes = new Set();          // active PluginScope instances
  const listeners = new Set();

  let dirty = false;
  let scheduled = false;

  const flushChanges = () => {
    scheduled = false;
    if (!dirty) return;
    dirty = false;
    const snap = snapshot();
    for (const fn of [...listeners]) {
      try { fn(snap); } catch (err) { console.error("[ark plugin-core]", err); }
    }
  };

  const notify = () => {
    dirty = true;
    if (scheduled) return;
    scheduled = true;
    if (typeof schedule === "function") {
      schedule(flushChanges);
    } else if (typeof queueMicrotask === "function") {
      queueMicrotask(flushChanges);
    } else {
      Promise.resolve().then(flushChanges);
    }
  };

  function createScope(pluginId) {
    const pid = String(pluginId || "").trim();
    if (!pid) throw new Error("PluginScope requires pluginId");
    const cleanups = [];
    let disposed = false;

    const addCleanup = (fn) => {
      if (typeof fn !== "function") return () => {};
      if (disposed) {
        try { fn(); } catch { /* ignore */ }
        return () => {};
      }
      let done = false;
      const runOnce = () => {
        if (done) return;
        done = true;
        try { fn(); } catch (err) { console.error("[ark plugin-core cleanup]", pid, err); }
      };
      cleanups.push(runOnce);
      return runOnce;
    };

    const scope = {
      pluginId: pid,
      get disposed() { return disposed; },

      onDispose(fn) {
        return addCleanup(fn);
      },

      effect(fn) {
        if (disposed || typeof fn !== "function") return () => {};
        const result = fn(scope);
        if (typeof result === "function") return addCleanup(result);
        return () => {};
      },

      on(target, event, handler, options) {
        if (disposed || !target || typeof target.addEventListener !== "function") return () => {};
        target.addEventListener(event, handler, options);
        return addCleanup(() => {
          try { target.removeEventListener(event, handler, options); } catch { /* ignore */ }
        });
      },

      registerCommand(cmd) {
        if (disposed || !cmd?.id) return () => {};
        const entry = {
          id: String(cmd.id),
          pluginId: pid,
          title: String(cmd.title || cmd.id),
          icon: String(cmd.icon || ""),
          category: String(cmd.category || ""),
          when: String(cmd.when || ""),
          handler: typeof cmd.handler === "function" ? cmd.handler : null,
          order: ++seq,
        };
        commands.set(entry.id, entry);
        notify();
        return addCleanup(() => {
          if (commands.get(entry.id) === entry) {
            commands.delete(entry.id);
            notify();
          }
        });
      },

      registerMenu(location, item) {
        if (disposed || !location || !item?.command) return () => {};
        const uid = `menu:${++seq}`;
        const entry = {
          uid,
          ...(item.id ? { id: String(item.id) } : {}),
          location: String(location),
          pluginId: pid,
          command: String(item.command),
          when: String(item.when || ""),
          group: String(item.group || ""),
          title: typeof item.title === "function" ? item.title : String(item.title || ""),
          icon: typeof item.icon === "function" ? item.icon : String(item.icon || ""),
          handler: typeof item.handler === "function" ? item.handler : null,
          order: seq,
        };
        menus.set(uid, entry);
        notify();
        return addCleanup(() => {
          if (menus.delete(uid)) notify();
        });
      },

      registerKeybinding(kb) {
        if (disposed || !kb?.command || !kb?.key) return () => {};
        const uid = `kb:${++seq}`;
        const entry = {
          uid,
          pluginId: pid,
          command: String(kb.command),
          key: String(kb.key),
          mac: String(kb.mac || ""),
          when: String(kb.when || ""),
          order: seq,
        };
        keybindings.set(uid, entry);
        notify();
        return addCleanup(() => {
          if (keybindings.delete(uid)) notify();
        });
      },

      registerStatusBar(item) {
        if (disposed || !item?.id) return () => {};
        const key = `${pid}:${String(item.id)}`;
        const existing = statusBar.get(key);
        const entry = {
          id: String(item.id),
          key,
          pluginId: pid,
          text: String(item.text || ""),
          tooltip: String(item.tooltip || ""),
          command: String(item.command || ""),
          alignment: item.alignment === "left" ? "left" : "right",
          priority: Number.isFinite(Number(item.priority)) ? Number(item.priority) : 0,
          when: String(item.when || ""),
          onClick: typeof item.onClick === "function" ? item.onClick : null,
          order: existing ? existing.order : ++seq,
        };
        statusBar.set(key, entry);
        notify();
        return addCleanup(() => {
          if (statusBar.get(key)?.pluginId === pid) {
            statusBar.delete(key);
            notify();
          }
        });
      },

      registerSlot(slot) {
        if (disposed || !slot?.target) return () => {};
        const uid = `slot:${++seq}`;
        const entry = {
          uid,
          id: String(slot.id || uid),
          pluginId: pid,
          target: String(slot.target),
          mode: ["before", "after", "replace"].includes(slot.mode) ? slot.mode : "after",
          entry: String(slot.entry || ""),
          component: String(slot.component || ""),
          height: Number.isFinite(Number(slot.height)) && Number(slot.height) > 0 ? Math.round(Number(slot.height)) : 0,
          bare: Boolean(slot.bare),
          render: typeof slot.render === "function" ? slot.render : null,
          when: String(slot.when || ""),
          order: seq,
        };
        slots.set(uid, entry);
        notify();
        return addCleanup(() => {
          if (slots.delete(uid)) notify();
        });
      },

      registerNavTab(tab) {
        if (disposed || !tab?.id) return () => {};
        const uid = `navtab:${pid}:${String(tab.id)}`;
        const entry = {
          uid, id: String(tab.id), pluginId: pid, title: String(tab.title || ""),
          titles: tab.titles && typeof tab.titles === "object" ? { ...tab.titles } : {},
          icon: String(tab.icon || "puzzle"), entry: String(tab.entry || ""),
          order: Number.isFinite(Number(tab.order)) ? Number(tab.order) : 0,
          when: String(tab.when || ""), seq: ++seq,
        };
        navTabs.set(uid, entry);
        notify();
        return addCleanup(() => { if (navTabs.get(uid) === entry) { navTabs.delete(uid); notify(); } });
      },

      registerHomeWidget(widget) {
        if (disposed || !widget?.id) return () => {};
        const uid = `plugin:${pid}:${String(widget.id)}`;
        const entry = {
          uid, id: String(widget.id), pluginId: pid, title: String(widget.title || ""),
          titles: widget.titles && typeof widget.titles === "object" ? { ...widget.titles } : {},
          icon: String(widget.icon || "puzzle"), entry: String(widget.entry || ""),
          defaultW: Number(widget.defaultW) || 4, defaultH: Number(widget.defaultH) || 4,
          minW: Number(widget.minW) || 2, maxW: Number(widget.maxW) || 12,
          minH: Number(widget.minH) || 2, maxH: Number(widget.maxH) || 12,
          minPxWidth: Number(widget.minPxWidth) || 220,
          heightMode: widget.heightMode === "flow" ? "flow" : "scroll",
          scopes: Array.isArray(widget.scopes) && widget.scopes.length ? [...widget.scopes] : ["project"],
          when: String(widget.when || ""), seq: ++seq,
        };
        homeWidgets.set(uid, entry);
        notify();
        return addCleanup(() => { if (homeWidgets.get(uid) === entry) { homeWidgets.delete(uid); notify(); } });
      },

      registerView(view) {
        if (disposed || !view?.id) return () => {};
        const uid = `view:${pid}:${String(view.id)}`;
        const entry = {
          uid, id: String(view.id), pluginId: pid, name: String(view.name || view.id),
          container: String(view.container || ""), slot: String(view.slot || ""),
          entry: String(view.entry || ""), when: String(view.when || ""), order: ++seq,
        };
        views.set(uid, entry);
        notify();
        return addCleanup(() => { if (views.get(uid) === entry) { views.delete(uid); notify(); } });
      },

      registerViewContainer(vc) {
        if (disposed || !vc?.id) return () => {};
        const uid = `vc:${pid}:${String(vc.id)}`;
        const entry = {
          uid, id: String(vc.id), pluginId: pid, title: String(vc.title || vc.id),
          icon: String(vc.icon || "puzzle"),
          location: ["left", "right", "bottom"].includes(vc.location) ? vc.location : "right",
          order: ++seq,
        };
        viewsContainers.set(uid, entry);
        notify();
        return addCleanup(() => { if (viewsContainers.get(uid) === entry) { viewsContainers.delete(uid); notify(); } });
      },

      registerConfig(config) {
        if (disposed || !config?.properties || typeof config.properties !== "object") return () => {};
        const entry = { pluginId: pid, title: String(config.title || ""), properties: { ...config.properties } };
        configs.set(pid, entry);
        notify();
        return addCleanup(() => { if (configs.get(pid) === entry) { configs.delete(pid); notify(); } });
      },

      registerContributions(manifest, { executeCommand = null, renderSlot = null } = {}) {
        const contrib = manifest?.contributes;
        if (!contrib || typeof contrib !== "object") return;
        for (const cmd of contrib.commands || []) {
          scope.registerCommand({ ...cmd, handler: executeCommand ? (...args) => executeCommand(cmd.id, ...args) : null });
        }
        if (contrib.menus && typeof contrib.menus === "object") {
          for (const [location, list] of Object.entries(contrib.menus)) {
            for (const item of Array.isArray(list) ? list : []) scope.registerMenu(location, item);
          }
        }
        for (const kb of contrib.keybindings || []) scope.registerKeybinding(kb);
        for (const vc of contrib.viewsContainers || []) scope.registerViewContainer(vc);
        for (const view of contrib.views || []) scope.registerView(view);
        for (const sb of contrib.statusBar || []) scope.registerStatusBar(sb);
        if (contrib.configuration) scope.registerConfig(contrib.configuration);
        for (const slot of contrib.slots || []) {
          scope.registerSlot({ ...slot, render: renderSlot ? (ctx) => renderSlot(slot, ctx) : null });
        }
        for (const tab of contrib.navTabs || []) scope.registerNavTab(tab);
        for (const hw of contrib.homeWidgets || []) scope.registerHomeWidget(hw);
      },

      dispose() {
        if (disposed) return;
        disposed = true;
        scopes.delete(scope);
        for (let i = cleanups.length - 1; i >= 0; i -= 1) {
          cleanups[i]();
        }
        cleanups.length = 0;
        notify();
      },
    };

    scopes.add(scope);
    return scope;
  }

  function disposePlugin(pluginId) {
    const pid = String(pluginId || "");
    for (const scope of [...scopes]) {
      if (scope.pluginId === pid) scope.dispose();
    }
  }

  function getCommands(context = null) {
    const list = [...commands.values()].sort((a, b) => a.order - b.order);
    return context ? list.filter((c) => evaluateWhen(c.when, context)) : list;
  }

  function getCommand(id) {
    return commands.get(String(id || "")) || null;
  }

  function executeCommand(id, ...args) {
    const cmd = getCommand(id);
    if (!cmd || typeof cmd.handler !== "function") return false;
    return cmd.handler(...args);
  }

  function getMenus(location, context = null) {
    const loc = String(location || "");
    const list = [...menus.values()]
      .filter((m) => m.location === loc)
      .sort((a, b) => a.order - b.order);
    return context ? list.filter((m) => evaluateWhen(m.when, context)) : list;
  }

  function getKeybindings(context = null) {
    const list = [...keybindings.values()].sort((a, b) => a.order - b.order);
    return context ? list.filter((k) => evaluateWhen(k.when, context)) : list;
  }

  function getStatusBarItems(context = null) {
    const list = [...statusBar.values()].sort((a, b) => (b.priority - a.priority) || (a.order - b.order));
    return context ? list.filter((s) => evaluateWhen(s.when, context)) : list;
  }

  function getSlots(target, context = null) {
    const tgt = String(target || "");
    const list = [...slots.values()]
      .filter((s) => s.target === tgt)
      .sort((a, b) => a.order - b.order);
    return context ? list.filter((s) => evaluateWhen(s.when, context)) : list;
  }

  function getNavTabs(context = null) {
    const list = [...navTabs.values()].sort((a, b) => (a.order - b.order) || (a.seq - b.seq));
    return context ? list.filter((tab) => evaluateWhen(tab.when, context)) : list;
  }

  function getHomeWidgets(context = null) {
    const list = [...homeWidgets.values()].sort((a, b) => a.seq - b.seq);
    return context ? list.filter((hw) => evaluateWhen(hw.when, context)) : list;
  }

  function getViews(context = null) {
    const list = [...views.values()].sort((a, b) => a.order - b.order);
    return context ? list.filter((v) => evaluateWhen(v.when, context)) : list;
  }

  function getViewContainers() {
    return [...viewsContainers.values()].sort((a, b) => a.order - b.order);
  }

  function getConfigSchema(pluginId) {
    return configs.get(String(pluginId || "")) || null;
  }

  function getAllConfigSchemas() {
    return [...configs.values()];
  }

  function hasActiveExtensions() {
    return commands.size > 0 || menus.size > 0 || keybindings.size > 0
      || statusBar.size > 0 || slots.size > 0 || navTabs.size > 0 || homeWidgets.size > 0
      || views.size > 0 || viewsContainers.size > 0 || configs.size > 0;
  }

  function snapshot() {
    return {
      commands: commands.size, menus: menus.size, keybindings: keybindings.size,
      statusBar: statusBar.size, slots: slots.size, navTabs: navTabs.size,
      homeWidgets: homeWidgets.size, views: views.size, viewsContainers: viewsContainers.size,
      configs: configs.size, scopes: scopes.size,
    };
  }

  function onChange(fn) {
    listeners.add(fn);
    return () => listeners.delete(fn);
  }

  return {
    createScope, disposePlugin, getCommands, getCommand, executeCommand,
    getMenus, getKeybindings, getStatusBarItems, getSlots, getNavTabs,
    getHomeWidgets, getViews, getViewContainers, getConfigSchema, getAllConfigSchemas,
    hasActiveExtensions, snapshot, onChange, flushChanges,
  };
}

export const pluginRegistry = createPluginRegistry();
