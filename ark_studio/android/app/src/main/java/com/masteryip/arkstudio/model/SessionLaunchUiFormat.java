/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collection;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/**
 * Pure-Java formatting, worker-list normalization, and validation helpers for the
 * ARK-styled New Session sheet ({@code SessionLaunch}, T-0381).
 */
public final class SessionLaunchUiFormat {
    public static final String SESSION_TYPE_STANDARD = "standard";
    public static final String SESSION_TYPE_REMOTE_WORKER = "remote_worker";

    private SessionLaunchUiFormat() {}

    /** Normalized remote computer (worker) descriptor from {@code GET /api/workers}. */
    public static final class WorkerInfo {
        public final String id;
        public final String name;
        public final String os;
        public final String arch;
        public final String rootName;
        public final boolean online;
        public final int syncedFiles;
        public final boolean allowExec;

        public WorkerInfo(
                String id,
                String name,
                String os,
                String arch,
                String rootName,
                boolean online,
                int syncedFiles,
                boolean allowExec) {
            this.id = id == null ? "" : id.trim();
            this.name = (name == null || name.trim().isEmpty()) ? this.id : name.trim();
            this.os = os == null ? "" : os.trim();
            this.arch = arch == null ? "" : arch.trim();
            this.rootName = rootName == null ? "" : rootName.trim();
            this.online = online;
            this.syncedFiles = Math.max(0, syncedFiles);
            this.allowExec = allowExec;
        }
    }

    /** Parses {@code GET /api/workers} into a list sorted online-first, then by name. */
    public static List<WorkerInfo> parseWorkers(JSONObject response) {
        if (response == null) return Collections.emptyList();
        JSONArray arr = response.optJSONArray("workers");
        if (arr == null || arr.length() == 0) return Collections.emptyList();
        List<WorkerInfo> out = new ArrayList<>();
        for (int i = 0; i < arr.length(); i++) {
            JSONObject o = arr.optJSONObject(i);
            if (o == null) continue;
            String id = o.isNull("id") ? "" : o.optString("id", "").trim();
            if (id.isEmpty()) continue;
            String name = o.isNull("name") ? "" : o.optString("name", "");
            String os = o.isNull("os") ? "" : o.optString("os", "");
            String arch = o.isNull("arch") ? "" : o.optString("arch", "");
            String rootName = o.isNull("root_name") ? "" : o.optString("root_name", "");
            boolean online = o.optBoolean("online", false);
            int syncedFiles = o.optInt("synced_files", 0);
            boolean allowExec = o.optBoolean("allow_exec", false);
            out.add(new WorkerInfo(id, name, os, arch, rootName, online, syncedFiles, allowExec));
        }
        out.sort((a, b) -> {
            int cmpOnline = Boolean.compare(b.online, a.online);
            if (cmpOnline != 0) return cmpOnline;
            return a.name.toLowerCase(Locale.ROOT).compareTo(b.name.toLowerCase(Locale.ROOT));
        });
        return out;
    }

    public static int countOnline(List<WorkerInfo> workers) {
        if (workers == null) return 0;
        int n = 0;
        for (WorkerInfo w : workers) {
            if (w != null && w.online) n++;
        }
        return n;
    }

    /** Picks the preferred worker if online, else the first online worker, else null. */
    public static WorkerInfo pickOnlineWorker(List<WorkerInfo> workers, String preferredId) {
        if (workers == null || workers.isEmpty()) return null;
        String pref = preferredId == null ? "" : preferredId.trim();
        if (!pref.isEmpty()) {
            for (WorkerInfo w : workers) {
                if (w != null && w.online && pref.equals(w.id)) return w;
            }
        }
        for (WorkerInfo w : workers) {
            if (w != null && w.online) return w;
        }
        return null;
    }

    /** Formats a worker picker label: {@code "MyLaptop · linux/amd64 · repo · 在线"}. */
    public static String formatWorkerOptionLabel(WorkerInfo w, String onlineLabel, String offlineLabel) {
        if (w == null) return "";
        StringBuilder sb = new StringBuilder(w.name);
        String osPart = w.os.isEmpty() ? "?" : w.os;
        String archPart = w.arch.isEmpty() ? "?" : w.arch;
        if (!w.os.isEmpty() || !w.arch.isEmpty()) {
            sb.append(" · ").append(osPart).append('/').append(archPart);
        }
        if (!w.rootName.isEmpty()) {
            sb.append(" · ").append(w.rootName);
        }
        String st = w.online ? onlineLabel : offlineLabel;
        if (st != null && !st.isEmpty()) {
            sb.append(" · ").append(st);
        }
        return sb.toString();
    }

    /** Normalized external tunnel device descriptor from {@code GET /api/devices} (or legacy {@code /api/workers}). */
    public static final class DeviceInfo {
        public final String id;
        public final String name;
        public final String os;
        public final String arch;
        public final String mode;
        public final String scope;
        public final boolean online;
        public final boolean allowExec;
        public final boolean readOnly;
        public final int gpuCount;
        public final boolean hasGpu;

        public DeviceInfo(
                String id,
                String name,
                String os,
                String arch,
                String mode,
                String scope,
                boolean online,
                boolean allowExec,
                boolean readOnly,
                int gpuCount,
                boolean hasGpu) {
            this.id = id == null ? "" : id.trim();
            this.name = (name == null || name.trim().isEmpty()) ? this.id : name.trim();
            this.os = os == null ? "" : os.trim();
            this.arch = arch == null ? "" : arch.trim();
            this.mode = mode == null ? "" : mode.trim();
            this.scope = scope == null ? "" : scope.trim();
            this.online = online;
            this.allowExec = allowExec;
            this.readOnly = readOnly;
            this.gpuCount = Math.max(0, gpuCount);
            this.hasGpu = hasGpu || this.gpuCount > 0;
        }
    }

    /** Parses {@code GET /api/devices} (falling back to {@code workers}) online-first, then by name. */
    public static List<DeviceInfo> parseDevices(JSONObject response) {
        if (response == null) return Collections.emptyList();
        JSONArray arr = response.optJSONArray("devices");
        if (arr == null || arr.length() == 0) arr = response.optJSONArray("workers");
        if (arr == null || arr.length() == 0) return Collections.emptyList();
        List<DeviceInfo> out = new ArrayList<>();
        for (int i = 0; i < arr.length(); i++) {
            JSONObject o = arr.optJSONObject(i);
            if (o == null) continue;
            String id = o.isNull("id") ? "" : o.optString("id", "").trim();
            if (id.isEmpty()) continue;
            String name = o.isNull("name") ? "" : o.optString("name", "");
            String os = o.isNull("os") ? "" : o.optString("os", "");
            String arch = o.isNull("arch") ? "" : o.optString("arch", "");
            String mode = o.isNull("mode") ? "" : o.optString("mode", "");
            String scope = o.isNull("scope") ? "" : o.optString("scope", "");
            boolean online = o.optBoolean("online", false);
            boolean allowExec = o.optBoolean("allow_exec", false);
            boolean readOnly = o.optBoolean("read_only", false);
            JSONObject caps = o.optJSONObject("capabilities");
            JSONObject tel = o.optJSONObject("telemetry");
            JSONArray gpus = tel == null ? null : tel.optJSONArray("gpus");
            int gpuCount = gpus == null ? o.optInt("gpu_count", 0) : gpus.length();
            boolean hasGpu =
                    o.optBoolean("has_gpu", false)
                            || (caps != null && caps.optBoolean("has_gpu", false))
                            || (tel != null && tel.optBoolean("has_gpu", false))
                            || gpuCount > 0;
            out.add(
                    new DeviceInfo(
                            id, name, os, arch, mode, scope, online, allowExec, readOnly, gpuCount, hasGpu));
        }
        out.sort((a, b) -> {
            int cmpOnline = Boolean.compare(b.online, a.online);
            if (cmpOnline != 0) return cmpOnline;
            return a.name.toLowerCase(Locale.ROOT).compareTo(b.name.toLowerCase(Locale.ROOT));
        });
        return out;
    }

    public static int countOnlineDevices(List<DeviceInfo> devices) {
        if (devices == null) return 0;
        int n = 0;
        for (DeviceInfo d : devices) {
            if (d != null && d.online) n++;
        }
        return n;
    }

    /** Deduplicates and trims preferred external device IDs while preserving order (T-0929). */
    public static List<String> normalizePreferredDevices(Collection<String> raw) {
        if (raw == null || raw.isEmpty()) return Collections.emptyList();
        Set<String> seen = new LinkedHashSet<>();
        for (String item : raw) {
            if (item == null) continue;
            String trimmed = item.trim();
            if (!trimmed.isEmpty()) seen.add(trimmed);
        }
        return new ArrayList<>(seen);
    }

    /** Formats a compact external device soft-affinity chip label. */
    public static String formatDeviceChipLabel(DeviceInfo d, String offlineLabel) {
        if (d == null) return "";
        StringBuilder sb = new StringBuilder();
        sb.append(d.online ? "● " : "○ ").append(d.name);
        if (d.gpuCount > 0) {
            sb.append(" · ").append(d.gpuCount).append(" GPU");
        } else if (d.hasGpu) {
            sb.append(" · GPU");
        }
        if (!d.online && offlineLabel != null && !offlineLabel.isEmpty()) {
            sb.append(" (").append(offlineLabel).append(')');
        }
        return sb.toString();
    }

    /** Builds the 1-line CLI command to connect a generic external tunnel device (T-0929). */
    public static String buildTunnelCommand(String serverUrl, String mintedToken) {
        String origin = normalizeOrigin(serverUrl);
        String tok = (mintedToken == null || mintedToken.trim().isEmpty())
                ? "\"$ARK_TOKEN\""
                : "\"" + mintedToken.trim() + "\"";
        return "ark-server tunnel --server " + origin + " --token " + tok + " --name MyDevice";
    }

    private static String normalizeOrigin(String serverUrl) {
        String origin = serverUrl == null ? "" : serverUrl.trim();
        int hash = origin.indexOf('#');
        if (hash >= 0) origin = origin.substring(0, hash);
        while (origin.endsWith("/")) origin = origin.substring(0, origin.length() - 1);
        return origin.isEmpty() ? "https://ark.example.com" : origin;
    }

    /** Builds the 1-line CLI command to attach a remote PC worker (aligned with Web tasks.js). */
    public static String buildWorkerCommand(String serverUrl, String mintedToken) {
        String origin = normalizeOrigin(serverUrl);
        String tok = (mintedToken == null || mintedToken.trim().isEmpty())
                ? "\"$ARK_TOKEN\""
                : "\"" + mintedToken.trim() + "\"";
        return "ark-server worker --server " + origin + " --dir . --token " + tok + " --name MyLaptop";
    }

    /** Returns true when the selected session type has a valid remote worker target (if needed). */
    public static boolean isRemoteTargetValid(boolean isRemoteWorker, String selectedWorkerId) {
        return !isRemoteWorker || (selectedWorkerId != null && !selectedWorkerId.trim().isEmpty());
    }

    /** Builds a compact summary pill for the collapsed Advanced Options header. */
    public static String advancedSummary(
            boolean isRemoteWorker,
            String customTitle,
            String treeId,
            String treeLabel,
            String cwd,
            String agentId,
            String agentLabel,
            String privateFallback,
            String remoteFallback) {
        List<String> parts = new ArrayList<>();
        if (isRemoteWorker) {
            if (remoteFallback != null && !remoteFallback.isEmpty()) parts.add(remoteFallback);
        } else if (treeId != null && !treeId.trim().isEmpty()) {
            String t = (treeLabel != null && !treeLabel.trim().isEmpty()) ? treeLabel.trim() : treeId.trim();
            int sep = t.indexOf(" · ");
            parts.add(sep > 0 ? t.substring(0, sep) : t);
        } else if (cwd != null && !cwd.trim().isEmpty()) {
            parts.add(cwd.trim());
        } else if (privateFallback != null && !privateFallback.isEmpty()) {
            parts.add(privateFallback);
        }
        if (agentId != null && !agentId.trim().isEmpty() && agentLabel != null && !agentLabel.trim().isEmpty()) {
            parts.add(agentLabel.trim());
        }
        if (customTitle != null && !customTitle.trim().isEmpty()) {
            String ct = customTitle.trim();
            parts.add(ct.length() > 14 ? ct.substring(0, 13) + "…" : ct);
        }
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < parts.size(); i++) {
            if (i > 0) sb.append(" · ");
            sb.append(parts.get(i));
        }
        return sb.toString();
    }
}
