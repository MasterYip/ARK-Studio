/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.time.Instant;
import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * Pure-Java contract models and helpers for T-0598 / T-0602 Assistant Auto-Approval
 * (policy config, hard safety redlines, bidirectional preferences, records, cooldowns).
 */
public final class AutoApprovalModel {
    public static final String MODE_OFF = "off";
    public static final String MODE_SHADOW = "shadow";
    public static final String MODE_AUTO = "auto";

    public static final int[] THRESHOLD_PRESETS = {90, 75, 60};
    public static final int[] COOLDOWN_OPTIONS = {0, 60, 300};

    private static final String[][] DEFAULT_REDLINES = {
        {"p0_importance", "P0 最高优先级事项", "P0 critical priority items"},
        {"explicit_human_tag", "带 needs:human / auto-approve:never 标签", "Tagged needs:human or auto-approve:never"},
        {"high_risk_domain", "高危域：生产部署、不可逆删除、公开发布、付费预算、权限与安全配置", "High-risk domains: production deploy, destructive delete, public release, billing, auth/security"},
        {"no_recommended_option", "开放决策无明确推荐选项", "Open decision without a clear recommended option"},
        {"open_comments_or_failed_checks", "存在未解决人工评论或失败门禁/检查", "Unresolved human comments or failed checks/gates"},
        {"consecutive_limit", "连续自动审批次数达到熔断上限", "Consecutive auto-approval circuit breaker limit reached"}
    };

    private AutoApprovalModel() {}

    public static final class Redline {
        public final String code;
        public final String labelZh;
        public final String labelEn;

        public Redline(String code, String labelZh, String labelEn) {
            this.code = nonNull(code);
            this.labelZh = nonNull(labelZh);
            this.labelEn = nonNull(labelEn);
        }

        public String label(boolean zh) {
            String primary = zh ? labelZh : labelEn;
            if (!primary.isEmpty()) return primary;
            return !labelEn.isEmpty() ? labelEn : code;
        }
    }

    public static final class Config {
        public final String mode;
        public final int threshold;
        public final int cooldownSec;
        public final int maxConsecutiveAuto;
        public final int consecutiveAuto;
        public final boolean planApproval;
        public final boolean decisionRecommended;
        public final boolean deliveryAcceptance;
        public final boolean canEdit;
        public final List<Redline> redlines;

        public Config(
                String mode,
                int threshold,
                int cooldownSec,
                int maxConsecutiveAuto,
                int consecutiveAuto,
                boolean planApproval,
                boolean decisionRecommended,
                boolean deliveryAcceptance,
                boolean canEdit,
                List<Redline> redlines) {
            this.mode = normalizeMode(mode);
            this.threshold = clamp(threshold, 0, 100);
            this.cooldownSec = clamp(cooldownSec, 0, 3600);
            this.maxConsecutiveAuto = clamp(maxConsecutiveAuto, 1, 100);
            this.consecutiveAuto = Math.max(0, consecutiveAuto);
            this.planApproval = planApproval;
            this.decisionRecommended = decisionRecommended;
            this.deliveryAcceptance = deliveryAcceptance;
            this.canEdit = canEdit;
            this.redlines = redlines == null ? defaultRedlines() : Collections.unmodifiableList(redlines);
        }

        public JSONObject toPatchJson() throws JSONException {
            JSONObject kinds = new JSONObject()
                    .put("plan_approval", planApproval)
                    .put("decision_recommended", decisionRecommended)
                    .put("delivery_acceptance", deliveryAcceptance);
            return new JSONObject()
                    .put("mode", mode)
                    .put("threshold", threshold)
                    .put("cooldown_sec", cooldownSec)
                    .put("max_consecutive_auto", maxConsecutiveAuto)
                    .put("allowed_kinds", kinds);
        }
    }

    public static final class Preference {
        public final String id;
        public final String polarity;
        public final String ruleText;
        public final String sourceUid;
        public final String unitType;
        public final String reviewKind;
        public final List<String> branches;
        public final List<String> tags;
        public final int hits;
        public final boolean enabled;
        public final String updatedAt;

        public Preference(
                String id,
                String polarity,
                String ruleText,
                String sourceUid,
                String unitType,
                String reviewKind,
                List<String> branches,
                List<String> tags,
                int hits,
                boolean enabled,
                String updatedAt) {
            this.id = nonNull(id);
            this.polarity = "negative".equalsIgnoreCase(nonNull(polarity)) ? "negative" : "positive";
            this.ruleText = nonNull(ruleText);
            this.sourceUid = nonNull(sourceUid);
            this.unitType = nonNull(unitType);
            this.reviewKind = nonNull(reviewKind);
            this.branches = branches == null ? Collections.emptyList() : Collections.unmodifiableList(branches);
            this.tags = tags == null ? Collections.emptyList() : Collections.unmodifiableList(tags);
            this.hits = Math.max(0, hits);
            this.enabled = enabled;
            this.updatedAt = nonNull(updatedAt);
        }

        public boolean isNegative() {
            return "negative".equals(polarity);
        }
    }

    public static final class Suggestion {
        public final String ruleText;
        public final String sourceUid;
        public final String title;
        public final String unitType;
        public final String reviewKind;
        public final List<String> branches;
        public final List<String> tags;
        public final List<String> redlineHits;

        public Suggestion(
                String ruleText,
                String sourceUid,
                String title,
                String unitType,
                String reviewKind,
                List<String> branches,
                List<String> tags,
                List<String> redlineHits) {
            this.ruleText = nonNull(ruleText);
            this.sourceUid = nonNull(sourceUid);
            this.title = nonNull(title);
            this.unitType = nonNull(unitType);
            this.reviewKind = nonNull(reviewKind);
            this.branches = branches == null ? Collections.emptyList() : Collections.unmodifiableList(branches);
            this.tags = tags == null ? Collections.emptyList() : Collections.unmodifiableList(tags);
            this.redlineHits = redlineHits == null ? Collections.emptyList() : Collections.unmodifiableList(redlineHits);
        }
    }

    public static final class Record {
        public final String id;
        public final String targetKind;
        public final String targetRef;
        public final String title;
        public final String decision;
        public final String action;
        public final String chosenOption;
        public final int confidence;
        public final String risk;
        public final String rationale;
        public final String status;
        public final String executeAt;
        public final String undoReason;
        public final String updatedAt;
        public final String createdAt;
        public final List<String> redlineHits;
        public final List<String> memberUids;

        public Record(
                String id,
                String targetKind,
                String targetRef,
                String title,
                String decision,
                String action,
                String chosenOption,
                int confidence,
                String risk,
                String rationale,
                String status,
                String executeAt,
                String undoReason,
                String updatedAt,
                String createdAt,
                List<String> redlineHits,
                List<String> memberUids) {
            this.id = nonNull(id);
            this.targetKind = nonNull(targetKind);
            this.targetRef = nonNull(targetRef);
            this.title = nonNull(title);
            this.decision = nonNull(decision);
            this.action = nonNull(action);
            this.chosenOption = nonNull(chosenOption);
            this.confidence = clamp(confidence, 0, 100);
            this.risk = nonNull(risk);
            this.rationale = nonNull(rationale);
            this.status = nonNull(status).toLowerCase(Locale.ROOT);
            this.executeAt = nonNull(executeAt);
            this.undoReason = nonNull(undoReason);
            this.updatedAt = nonNull(updatedAt);
            this.createdAt = nonNull(createdAt);
            this.redlineHits = redlineHits == null ? Collections.emptyList() : Collections.unmodifiableList(redlineHits);
            this.memberUids = memberUids == null ? Collections.emptyList() : Collections.unmodifiableList(memberUids);
        }

        public boolean isPendingCooldown() {
            return "pending_cooldown".equals(status);
        }

        public boolean isExecuted() {
            return "executed".equals(status);
        }

        public boolean isShadowAutoAct() {
            return "shadow".equals(status) && "auto_act".equals(decision);
        }

        public boolean isUndone() {
            return "undone".equals(status);
        }

        public String latestTime() {
            return !updatedAt.isEmpty() ? updatedAt : createdAt;
        }
    }

    public static Config parseConfigResponse(JSONObject resp) {
        JSONObject cfg = resp == null ? null : resp.optJSONObject("config");
        if (cfg == null) cfg = resp;
        JSONObject kinds = cfg == null ? null : cfg.optJSONObject("allowed_kinds");
        List<Redline> redlines = new ArrayList<>();
        JSONArray rlArr = resp == null ? null : resp.optJSONArray("redlines");
        if (rlArr != null) {
            for (int i = 0; i < rlArr.length(); i++) {
                JSONObject o = rlArr.optJSONObject(i);
                if (o == null) continue;
                String code = o.optString("code", "").trim();
                if (!code.isEmpty()) {
                    redlines.add(new Redline(code, o.optString("label_zh", ""), o.optString("label_en", "")));
                }
            }
        }
        if (redlines.isEmpty()) redlines = defaultRedlines();
        return new Config(
                cfg == null ? MODE_OFF : cfg.optString("mode", MODE_OFF),
                cfg == null ? 75 : cfg.optInt("threshold", 75),
                cfg == null ? 60 : cfg.optInt("cooldown_sec", 60),
                cfg == null ? 10 : cfg.optInt("max_consecutive_auto", 10),
                cfg == null ? 0 : cfg.optInt("consecutive_auto", 0),
                kinds == null || kinds.optBoolean("plan_approval", true),
                kinds == null || kinds.optBoolean("decision_recommended", true),
                kinds != null && kinds.optBoolean("delivery_acceptance", false),
                resp != null && resp.optBoolean("can_edit", false),
                redlines);
    }

    public static List<Redline> defaultRedlines() {
        List<Redline> out = new ArrayList<>(DEFAULT_REDLINES.length);
        for (String[] r : DEFAULT_REDLINES) out.add(new Redline(r[0], r[1], r[2]));
        return Collections.unmodifiableList(out);
    }

    public static List<Preference> parsePreferences(JSONObject resp) {
        List<Preference> out = new ArrayList<>();
        JSONArray arr = resp == null ? null : resp.optJSONArray("preferences");
        if (arr == null) return out;
        for (int i = 0; i < arr.length(); i++) {
            JSONObject o = arr.optJSONObject(i);
            if (o == null) continue;
            JSONObject m = o.optJSONObject("match");
            out.add(new Preference(
                    o.optString("id", ""),
                    o.optString("polarity", "positive"),
                    o.optString("rule_text", ""),
                    o.optString("source_uid", ""),
                    m == null ? "" : m.optString("unit_type", ""),
                    m == null ? "" : m.optString("review_kind", ""),
                    stringList(m == null ? null : m.optJSONArray("branches")),
                    stringList(m == null ? null : m.optJSONArray("tags")),
                    o.optInt("hits", 0),
                    o.optBoolean("enabled", true),
                    o.optString("updated_at", "")));
        }
        return out;
    }

    public static Suggestion parseSuggestion(JSONObject resp) {
        if (resp == null) return new Suggestion("", "", "", "", "", null, null, null);
        JSONObject m = resp.optJSONObject("match");
        return new Suggestion(
                resp.optString("rule_text", ""),
                resp.optString("source_uid", ""),
                resp.optString("title", ""),
                m != null && !m.optString("unit_type", "").isEmpty()
                        ? m.optString("unit_type", "")
                        : resp.optString("unit_type", ""),
                m != null && !m.optString("review_kind", "").isEmpty()
                        ? m.optString("review_kind", "")
                        : resp.optString("review_kind", ""),
                stringList(m == null ? null : m.optJSONArray("branches")),
                stringList(m == null ? null : m.optJSONArray("tags")),
                stringList(resp.optJSONArray("redline_hits")));
    }

    public static Suggestion buildFallback(
            String ref, String title, String unitType, String reviewKind, List<String> branches, boolean zh) {
        String rk = nonNull(reviewKind);
        String ut = nonNull(unitType);
        String br = (branches != null && !branches.isEmpty()) ? branches.get(0) : "";
        String rule = zh
                ? ("同类低风险" + kindLabel(rk, ut, true) + (br.isEmpty() ? "" : "（" + br + "）") + "可由助手自动审批")
                : ("Auto-approve similar low-risk " + kindLabel(rk, ut, false) + (br.isEmpty() ? "" : " in " + br));
        return new Suggestion(rule, ref, title, ut, rk, branches, Collections.emptyList(), Collections.emptyList());
    }

    public static List<Record> parseRecords(JSONObject resp) {
        List<Record> out = new ArrayList<>();
        JSONArray arr = resp == null ? null : resp.optJSONArray("records");
        if (arr == null) return out;
        for (int i = 0; i < arr.length(); i++) {
            JSONObject o = arr.optJSONObject(i);
            if (o == null) continue;
            out.add(new Record(
                    o.optString("id", ""),
                    o.optString("target_kind", ""),
                    o.optString("target_ref", ""),
                    o.optString("title", ""),
                    o.optString("decision", ""),
                    o.optString("action", ""),
                    o.optString("chosen_option", ""),
                    o.optInt("confidence", 0),
                    o.optString("risk", ""),
                    o.optString("rationale", ""),
                    o.optString("status", ""),
                    o.optString("execute_at", ""),
                    o.optString("undo_reason", ""),
                    o.optString("updated_at", ""),
                    o.optString("created_at", ""),
                    stringList(o.optJSONArray("redline_hits")),
                    stringList(o.optJSONArray("member_uids"))));
        }
        return out;
    }

    public static Map<String, Record> indexByTarget(List<Record> records) {
        Map<String, Record> map = new LinkedHashMap<>();
        if (records == null) return map;
        for (Record rec : records) {
            if (rec == null || rec.targetRef.isEmpty()) continue;
            putIfHigher(map, rec.targetRef, rec);
            for (String mUid : rec.memberUids) {
                if (!mUid.isEmpty() && !map.containsKey(mUid)) {
                    putIfHigher(map, mUid, rec);
                }
            }
        }
        return map;
    }

    private static void putIfHigher(Map<String, Record> map, String key, Record candidate) {
        Record prev = map.get(key);
        if (prev == null) {
            map.put(key, candidate);
            return;
        }
        int cp = statusPriority(candidate.status);
        int pp = statusPriority(prev.status);
        if (cp > pp || (cp == pp && candidate.latestTime().compareTo(prev.latestTime()) > 0)) {
            map.put(key, candidate);
        }
    }

    public static int statusPriority(String status) {
        if ("pending_cooldown".equals(status)) return 5;
        if ("executed".equals(status)) return 4;
        if ("shadow".equals(status)) return 3;
        if ("undone".equals(status)) return 2;
        if ("cancelled".equals(status)) return 1;
        return 0;
    }

    public static long parseIsoEpochMs(String iso) {
        if (iso == null || iso.trim().isEmpty()) return 0L;
        try {
            return Instant.parse(iso.trim()).toEpochMilli();
        } catch (Exception ignored) {
            return 0L;
        }
    }

    public static int remainingCooldownSeconds(Record rec, long nowMs) {
        if (rec == null || !rec.isPendingCooldown()) return -1;
        long target = parseIsoEpochMs(rec.executeAt);
        if (target <= 0L) return 0;
        long diff = target - nowMs;
        return diff <= 0L ? 0 : (int) ((diff + 999L) / 1000L);
    }

    public static String formatCooldown(int sec, boolean zh) {
        int s = Math.max(0, sec);
        if (s < 60) return s + (zh ? "秒" : "s");
        int m = s / 60;
        int rem = s % 60;
        if (rem == 0) return m + (zh ? "分" : "m");
        return zh ? (m + "分" + rem + "秒") : (m + "m " + rem + "s");
    }

    public static JSONObject buildPreferenceBody(
            String polarity,
            String ruleText,
            String sourceUid,
            String unitType,
            String reviewKind,
            List<String> branches,
            List<String> tags,
            boolean enabled)
            throws JSONException {
        JSONObject match = new JSONObject();
        if (!nonNull(unitType).isEmpty()) match.put("unit_type", unitType.trim());
        if (!nonNull(reviewKind).isEmpty()) match.put("review_kind", reviewKind.trim());
        if (branches != null && !branches.isEmpty()) match.put("branches", new JSONArray(branches));
        if (tags != null && !tags.isEmpty()) match.put("tags", new JSONArray(tags));
        JSONObject body = new JSONObject()
                .put("polarity", "negative".equalsIgnoreCase(nonNull(polarity)) ? "negative" : "positive")
                .put("rule_text", nonNull(ruleText).trim())
                .put("enabled", enabled)
                .put("match", match);
        if (!nonNull(sourceUid).isEmpty()) body.put("source_uid", sourceUid.trim());
        return body;
    }

    public static List<String> formatMatchChips(
            String unitType, String reviewKind, List<String> branches, List<String> tags, boolean zh) {
        List<String> out = new ArrayList<>();
        if (!nonNull(reviewKind).isEmpty()) out.add(kindLabel(reviewKind, "", zh));
        if (!nonNull(unitType).isEmpty()) out.add("type:" + unitType);
        if (branches != null) {
            for (String b : branches) {
                if (!nonNull(b).isEmpty()) out.add("branch:" + b);
            }
        }
        if (tags != null) {
            for (String t : tags) {
                if (!nonNull(t).isEmpty()) out.add(t);
            }
        }
        return out;
    }

    public static String extractRecommendedOption(String body) {
        if (body == null || body.isEmpty()) return "";
        int pos = 0;
        int len = body.length();
        boolean inOptions = false;
        while (pos < len) {
            int nl = body.indexOf('\n', pos);
            int end = nl < 0 ? len : nl;
            String line = body.substring(pos, end).trim();
            pos = nl < 0 ? len : nl + 1;
            if (line.startsWith("##")) {
                String h = line.toLowerCase(Locale.ROOT);
                inOptions = h.contains("option") || line.contains("选项");
                continue;
            }
            if (!inOptions) continue;
            if (line.startsWith("- ") || line.startsWith("* ")) {
                String opt = line.substring(2).trim();
                String low = opt.toLowerCase(Locale.ROOT);
                if (low.contains("recommended") || opt.contains("推荐")) {
                    return opt;
                }
            }
        }
        return "";
    }

    public static List<String> splitCsv(String raw) {
        List<String> out = new ArrayList<>();
        if (raw == null || raw.trim().isEmpty()) return out;
        int start = 0;
        int len = raw.length();
        while (start <= len) {
            int comma = raw.indexOf(',', start);
            int cnComma = raw.indexOf('，', start);
            int next = (comma >= 0 && cnComma >= 0) ? Math.min(comma, cnComma) : Math.max(comma, cnComma);
            String part = (next < 0 ? raw.substring(start) : raw.substring(start, next)).trim();
            if (!part.isEmpty() && !out.contains(part)) out.add(part);
            if (next < 0) break;
            start = next + 1;
        }
        return out;
    }

    public static String joinCsv(List<String> items) {
        if (items == null || items.isEmpty()) return "";
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < items.size(); i++) {
            if (i > 0) sb.append(", ");
            sb.append(items.get(i));
        }
        return sb.toString();
    }

    public static boolean isUnsupportedStatus(int status, String code) {
        if (status == 404) return true;
        if (status != 403) return false;
        String c = nonNull(code);
        return "MOBILE_SCOPE".equals(c) || (c.startsWith("MOBILE_") && c.endsWith("_BLOCKED"));
    }

    public static String normalizeMode(String mode) {
        String m = nonNull(mode).trim().toLowerCase(Locale.ROOT);
        if (MODE_SHADOW.equals(m) || MODE_AUTO.equals(m)) return m;
        return MODE_OFF;
    }

    public static String kindLabel(String reviewKind, String unitType, boolean zh) {
        String rk = nonNull(reviewKind).toLowerCase(Locale.ROOT);
        if ("approval".equals(rk)) return zh ? "计划审批" : "plan approval";
        if ("acceptance".equals(rk)) return zh ? "成果验收" : "delivery acceptance";
        if ("decision".equals(rk) || "decision".equalsIgnoreCase(nonNull(unitType))) {
            return zh ? "决策项" : "decision";
        }
        return zh ? "审阅项" : "review item";
    }

    public static String redlineLabel(String code, boolean zh) {
        for (String[] r : DEFAULT_REDLINES) {
            if (r[0].equals(code)) return zh ? r[1] : r[2];
        }
        return nonNull(code);
    }

    public static String tr(boolean zh, String zhText, String enText) {
        return zh ? zhText : enText;
    }

    private static List<String> stringList(JSONArray arr) {
        if (arr == null || arr.length() == 0) return Collections.emptyList();
        List<String> out = new ArrayList<>(arr.length());
        for (int i = 0; i < arr.length(); i++) {
            String s = arr.optString(i, "").trim();
            if (!s.isEmpty()) out.add(s);
        }
        return out;
    }

    private static String nonNull(String s) {
        return s == null ? "" : s;
    }

    private static int clamp(int v, int lo, int hi) {
        return Math.max(lo, Math.min(hi, v));
    }
}
