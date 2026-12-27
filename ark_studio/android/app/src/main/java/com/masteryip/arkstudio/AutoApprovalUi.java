/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.AutoApprovalModel;
import com.masteryip.arkstudio.model.AutoApprovalModel.Record;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * Per-project auto-approval record cache, reusable card status strips (Shadow / 60s cooldown /
 * Executed undo / Undone), and feed/detail 1-second cooldown ticker controllers (T-0602).
 */
final class AutoApprovalUi implements View.OnClickListener {
    private static final long CACHE_TTL_MS = 15_000L;
    private static final int MAX_FANOUT_PROJECTS = 12;
    private static final AutoApprovalUi CLICKER = new AutoApprovalUi();

    private static final class CacheEntry {
        final Map<String, Record> byRef;
        final AutoApprovalModel.Config config;
        final AutoApprovalModel.ProjectPolicy policy;
        final long fetchedAtMs;

        CacheEntry(Map<String, Record> byRef, AutoApprovalModel.Config config,
                AutoApprovalModel.ProjectPolicy policy, long fetchedAtMs) {
            this.byRef = byRef; this.config = config; this.policy = policy; this.fetchedAtMs = fetchedAtMs;
        }
    }

    private static final ConcurrentHashMap<String, CacheEntry> CACHE = new ConcurrentHashMap<>();
    private static final ConcurrentHashMap<String, Long> UNSUPPORTED = new ConcurrentHashMap<>();

    private AutoApprovalUi() {}

    private static boolean alive(BaseActivity a) { return a != null && !a.isFinishing() && !a.isDestroyed(); }

    static boolean isZh(Context c) {
        if (c == null) return true;
        String mode = AppLanguage.currentMode(c);
        if (AppLanguage.MODE_ZH.equals(mode)) return true;
        if (AppLanguage.MODE_EN.equals(mode)) return false;
        Locale loc = c.getResources().getConfiguration().getLocales().get(0);
        return loc != null && loc.getLanguage().toLowerCase(Locale.ROOT).startsWith("zh");
    }

    static String effectivePid(AccountSession s, String projectId) {
        return (projectId != null && !projectId.isEmpty()) ? projectId : (s == null ? "" : s.projectId);
    }

    private static String cacheKey(AccountSession s, String projectId) {
        return (s == null ? "" : (s.serverUrl + "\n" + s.user)) + "\n" + effectivePid(s, projectId);
    }

    static boolean isServerUnsupported(AccountSession s) {
        if (s == null || s.serverUrl.isEmpty()) return false;
        Long ts = UNSUPPORTED.get(s.serverUrl);
        return ts != null && (System.currentTimeMillis() - ts) < 300_000L;
    }

    static void invalidateProject(AccountSession s, String projectId) {
        CACHE.remove(cacheKey(s, projectId));
        if (s != null && !s.serverUrl.isEmpty()) UNSUPPORTED.remove(s.serverUrl);
    }

    static void invalidateAll(AccountSession s) {
        if (s == null) return;
        String prefix = s.serverUrl + "\n" + s.user + "\n";
        for (String k : CACHE.keySet()) if (k.startsWith(prefix)) CACHE.remove(k);
        if (!s.serverUrl.isEmpty()) UNSUPPORTED.remove(s.serverUrl);
    }

    static void fetchProjectRecordsSync(
            ArkClient scoped, AccountSession session, String projectId, boolean forceFresh) {
        if (scoped == null || session == null || isServerUnsupported(session)) return;
        String pid = effectivePid(session, projectId);
        if (pid.isEmpty()) return;
        String key = cacheKey(session, pid);
        CacheEntry prev = CACHE.get(key);
        long now = System.currentTimeMillis();
        if (!forceFresh && prev != null && (now - prev.fetchedAtMs) < CACHE_TTL_MS) return;
        try {
            JSONObject resp = forceFresh
                    ? scoped.getFresh("/api/auto-approval/records?limit=80")
                    : scoped.get("/api/auto-approval/records?limit=80");
            List<Record> list = AutoApprovalModel.parseRecords(resp);
            AutoApprovalModel.Config cfg = AutoApprovalModel.parseRecordsConfig(resp);
            AutoApprovalModel.ProjectPolicy pol = AutoApprovalModel.parseRecordsProjectPolicy(resp);
            List<Record> visible = AutoApprovalModel.filterVisibleRecords(list, cfg, pol);
            CACHE.put(key, new CacheEntry(AutoApprovalModel.indexByTarget(visible), cfg, pol, System.currentTimeMillis()));
        } catch (ApiException e) {
            if (AutoApprovalModel.isUnsupportedStatus(e.getStatus(), e.getCode())
                    && !session.serverUrl.isEmpty()) {
                UNSUPPORTED.put(session.serverUrl, System.currentTimeMillis());
            }
        } catch (Exception ignored) {
        }
    }

    private static final class FetchTask implements Runnable {
        final int op; // 1=single, 2=history, 3=expiryFeed, 4=expiryDetail, 5=feedRebind, 6=detailRefresh, 7=cancelDone
        final BaseActivity a;
        final Object ref;
        final Runnable onDone;
        final String pid;
        final boolean forceFresh;
        ArkClient baseApi;
        AccountSession snap;
        AtomicInteger remaining;

        FetchTask(int op, BaseActivity a, Object ref, Runnable onDone, String pid, boolean forceFresh) {
            this.op = op; this.a = a; this.ref = ref; this.onDone = onDone;
            this.pid = pid; this.forceFresh = forceFresh;
        }

        FetchTask(int op, BaseActivity a, Object ref, Runnable onDone) { this(op, a, ref, onDone, "", false); }

        @Override
        public void run() {
            if (op == 1) {
                try {
                    fetchProjectRecordsSync(baseApi.forProject(pid), snap, pid, forceFresh);
                } finally {
                    if (remaining != null && remaining.decrementAndGet() == 0
                            && onDone != null && alive(a)) {
                        Async.main().post(onDone);
                    }
                }
            } else if (op == 2) {
                if (!alive(a)) return;
                Slot slot = (Slot) ref;
                Record loaded = lookup(a.session, pid, slot.ref);
                if (loaded != null) bindSlot(a, slot, loaded, onDone);
            } else if (op == 3) {
                if (ref instanceof FeedController) ((FeedController) ref).clearExpiry();
                if (!alive(a)) return;
                invalidateAll(a.session);
                if (onDone != null) onDone.run();
            } else if (op == 4) {
                if (ref instanceof DetailController) ((DetailController) ref).clearExpiry();
                if (!alive(a)) return;
                invalidateProject(a.session, pid);
                if (a instanceof SimpleFeedDetailActivity) ((SimpleFeedDetailActivity) a).reload();
            } else if (op == 5) {
                if (alive(a)) ((FeedController) ref).rebindHost();
            } else if (op == 6) {
                if (alive(a)) ((DetailController) ref).refreshSlot();
            } else if (op == 7) {
                Slot slot = (Slot) ref;
                slot.boundRecord = null;
                slot.btnAction = 0;
                slot.box.setVisibility(View.GONE);
                applyActionHighlight(a, slot.primaryPill, slot.primaryBadge,
                        slot.primaryActionName, slot.primaryOrigBg, null);
                if (onDone != null) onDone.run();
            }
        }
    }

    static void fetchProjectsAsync(
            BaseActivity a, Set<String> projectIds, boolean forceFresh, Runnable onDone) {
        if (a == null || a.api == null || a.session == null || isServerUnsupported(a.session)) return;
        List<String> targets = new ArrayList<>();
        long now = System.currentTimeMillis();
        for (String raw : projectIds) {
            String pid = effectivePid(a.session, raw);
            if (pid.isEmpty() || targets.contains(pid)) continue;
            CacheEntry cur = CACHE.get(cacheKey(a.session, pid));
            if (forceFresh || cur == null || (now - cur.fetchedAtMs) >= CACHE_TTL_MS) {
                targets.add(pid);
                if (targets.size() >= MAX_FANOUT_PROJECTS) break;
            }
        }
        if (targets.isEmpty()) {
            if (onDone != null) Async.main().post(onDone);
            return;
        }
        ArkClient scopedClient = a.api.copyWithTimeouts(4500, 9000);
        AccountSession snap = a.session;
        AtomicInteger remaining = new AtomicInteger(targets.size());
        for (String p : targets) {
            FetchTask sub = new FetchTask(1, a, null, onDone, p, forceFresh);
            sub.baseApi = scopedClient;
            sub.snap = snap;
            sub.remaining = remaining;
            Async.runBackground(sub);
        }
    }

    static Record lookup(AccountSession s, String projectId, String ref) {
        return lookupChecked(s, projectId, ref, "");
    }

    static Record lookupChecked(AccountSession s, String projectId, String ref, String fallbackKind) {
        if (s == null || ref == null || ref.isEmpty()) return null;
        CacheEntry entry = CACHE.get(cacheKey(s, projectId));
        if (entry == null) return null;
        Record r = entry.byRef.get(ref);
        return (r != null && AutoApprovalModel.isRecordVisible(r, entry.config, entry.policy, fallbackKind)) ? r : null;
    }

    static Record lookupForItem(AccountSession s, SimpleFeedModel.FeedItem item) {
        if (s == null || item == null || item.isSession()
                || com.masteryip.arkstudio.model.AssistantNoticesModel.isByAssistant(item)) return null;
        String pid = effectivePid(s, item.projectId);
        String fk = (SimpleFeedModel.KIND_DECISION.equals(item.kind) || "decision".equalsIgnoreCase(item.unitType))
                ? "decision" : (!TextUtils.isEmpty(item.reviewKind) ? item.reviewKind : (item.kind == null ? "" : item.kind));
        Record r = lookupChecked(s, pid, item.reviewGroupId, fk);
        if (r != null) return r;
        r = lookupChecked(s, pid, item.unitUid, fk);
        if (r != null) return r;
        r = lookupChecked(s, pid, item.uid, fk);
        if (r != null) return r;
        for (String mUid : item.groupMemberUids) if ((r = lookupChecked(s, pid, mUid, fk)) != null) return r;
        return null;
    }

    // ------------------------------------------------------------- Card strip slots

    private static final class Slot {
        final BaseActivity a;
        final LinearLayout box;
        final TextView titleTv, subTv, actionBtn;
        final String projectId, ref;
        final SimpleFeedModel.FeedItem feedItem;
        final Runnable onClick;
        Runnable onChanged;
        Record boundRecord;
        int btnAction, primaryOrigBg; // btnAction: 1 = cancel, 2 = undo
        boolean expiryRefreshScheduled;
        LinearLayout primaryPill;
        TextView primaryBadge;
        String primaryActionName;

        Slot(BaseActivity a, LinearLayout box, TextView titleTv, TextView subTv, TextView actionBtn,
             String projectId, SimpleFeedModel.FeedItem feedItem, String ref, Runnable onClick) {
            this.a = a; this.box = box; this.titleTv = titleTv; this.subTv = subTv;
            this.actionBtn = actionBtn; this.projectId = projectId; this.feedItem = feedItem;
            this.ref = ref; this.onClick = onClick;
        }
    }

    @Override
    public void onClick(View v) {
        Object tag = v.getTag();
        if (!(tag instanceof Slot)) return;
        Slot slot = (Slot) tag;
        if (v instanceof ImageView && slot.feedItem != null) {
            NodeMenu.showForFeedItem(slot.a, FeedReadStateResolver.liveItemForView(slot.box, slot.feedItem), slot.onClick, slot.onChanged);
            return;
        }
        Record rec = slot.boundRecord;
        if (rec == null) return;
        String pid = effectivePid(slot.a.session, slot.projectId);
        if (slot.btnAction == 1) {
            AutoApprovalDialogs.cancelCooldown(slot.a, pid, rec, new FetchTask(7, slot.a, slot, slot.onChanged));
        } else if (slot.btnAction == 2) {
            AutoApprovalDialogs.showUndoDialog(slot.a, pid, rec, slot.onChanged);
        }
    }

    private static Slot createSlot(
            BaseActivity a, String projectId, SimpleFeedModel.FeedItem item,
            String ref, Runnable onClick, boolean compact) {
        LinearLayout box = Ui.column(a);
        box.setVisibility(View.GONE);
        int padH = Ui.dp(a, compact ? 7 : 10);
        int padV = Ui.dp(a, compact ? 5 : 7);
        box.setPadding(padH, padV, padH, padV);

        LinearLayout top = Ui.row(a);
        top.setGravity(Gravity.CENTER_VERTICAL);
        TextView titleTv = Ui.label(a, "", compact ? 11f : 12f, Ui.text(a), true);
        titleTv.setMaxLines(2);
        titleTv.setEllipsize(TextUtils.TruncateAt.END);
        top.addView(titleTv, Ui.lp(0, Ui.WRAP, 1));

        TextView actionBtn = Ui.oneLine(Ui.label(a, "", compact ? 10.5f : 11.5f, Ui.text(a), true));
        actionBtn.setPadding(Ui.dp(a, 8), Ui.dp(a, 3), Ui.dp(a, 8), Ui.dp(a, 3));
        actionBtn.setVisibility(View.GONE);
        top.addView(actionBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        box.addView(top, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView subTv = Ui.label(a, "", compact ? 10.5f : 11.5f, Ui.muted(a), false);
        subTv.setMaxLines(compact ? 1 : 2);
        subTv.setEllipsize(TextUtils.TruncateAt.END);
        subTv.setVisibility(View.GONE);
        box.addView(subTv, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        Slot slot = new Slot(a, box, titleTv, subTv, actionBtn, projectId, item, ref, onClick);
        actionBtn.setTag(slot);
        Ui.clickable(actionBtn, CLICKER);
        return slot;
    }

    static TextView attachActionBadge(BaseActivity a, LinearLayout pill) {
        if (a == null || pill == null) return null;
        TextView badge = Ui.oneLine(Ui.label(a, "", 9.5f, Ui.accent(a), true));
        badge.setPadding(Ui.dp(a, 5), Ui.dp(a, 1), Ui.dp(a, 5), Ui.dp(a, 1));
        badge.setVisibility(View.GONE);
        pill.addView(badge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
        return badge;
    }

    static void applyActionHighlight(
            BaseActivity a, LinearLayout pill, TextView badge,
            String actionName, int normalBg, Record rec) {
        if (a == null || pill == null || actionName == null || actionName.isEmpty()) return;
        String suggested = AutoApprovalModel.resolveSuggestedAction(rec);
        if (actionName.equals(suggested) && rec != null) {
            boolean cd = rec.isPendingCooldown();
            int accent = cd ? Ui.semWarn(a) : Ui.accent(a);
            int fill = cd ? Ui.semWarnBg(a) : Ui.accentSoft(a);
            pill.setBackground(Ui.rounded(fill, accent, a, 999));
            if (badge != null) {
                boolean zh = isZh(a);
                badge.setText(cd
                        ? AutoApprovalModel.tr(zh, "倒计时中", "Cooling")
                        : AutoApprovalModel.tr(zh, "助手建议", "Suggested"));
                badge.setTextColor(accent);
                badge.setBackground(Ui.rounded(Ui.cardColor(a), accent, a, 999));
                badge.setVisibility(View.VISIBLE);
            }
        } else {
            pill.setBackground(Ui.rounded(normalBg, 0, a, 999));
            if (badge != null) badge.setVisibility(View.GONE);
        }
    }

    private static boolean bindSlot(BaseActivity a, Slot slot, Record rec, Runnable onChanged) {
        slot.boundRecord = rec;
        slot.onChanged = onChanged;
        slot.btnAction = 0;
        applyActionHighlight(a, slot.primaryPill, slot.primaryBadge,
                slot.primaryActionName, slot.primaryOrigBg, rec);
        if (rec == null || (!rec.isPendingCooldown() && !rec.isExecuted()
                && !rec.isShadowAutoAct() && !rec.isRedlineBlocked()
                && !rec.isShadowEscalate() && !rec.isUndone())) {
            slot.box.setVisibility(View.GONE);
            return false;
        }
        boolean zh = isZh(a);
        boolean readOnly = a.session != null && a.session.isReadOnly();
        int fg, bg, stroke = Ui.border(a);
        String headline, sub = "", btnText = "";

        if (rec.isPendingCooldown()) {
            fg = Ui.semWarn(a); bg = Ui.semWarnBg(a);
            headline = cooldownHeadline(rec, AutoApprovalModel.remainingCooldownSeconds(rec, System.currentTimeMillis()), zh);
            sub = !rec.chosenOption.isEmpty()
                    ? (rec.chosenOption + (rec.rationale.isEmpty() ? "" : " · " + rec.rationale)) : rec.rationale;
            if (!readOnly) { btnText = AutoApprovalModel.tr(zh, "立即叫停", "Stop now"); slot.btnAction = 1; }
        } else if (rec.isExecuted()) {
            fg = Ui.semOk(a); bg = Ui.semOkBg(a);
            headline = AutoApprovalModel.tr(zh, "助手已自动处理", "Auto-approved") + " · " + rec.confidence + "%";
            sub = !rec.chosenOption.isEmpty() ? rec.chosenOption : rec.rationale;
            if (!readOnly) { btnText = AutoApprovalModel.tr(zh, "撤回并改判", "Undo"); slot.btnAction = 2; }
        } else if (rec.isShadowAutoAct()) {
            fg = Ui.semInfo(a); bg = Ui.semInfoBg(a);
            headline = AutoApprovalModel.tr(zh, "助手建议自动通过", "Assistant suggests auto-approve") + " · " + rec.confidence + "%";
            sub = !rec.chosenOption.isEmpty()
                    ? (rec.chosenOption + (rec.rationale.isEmpty() ? "" : " · " + rec.rationale)) : rec.rationale;
        } else if (rec.isRedlineBlocked()) {
            fg = Ui.semError(a); bg = Ui.semErrorBg(a); stroke = fg;
            String hits = AutoApprovalModel.formatRedlineHitsShort(rec.redlineHits, zh);
            if (hits.isEmpty()) hits = TextUtils.join(", ", rec.redlineHits);
            headline = zh ? ("硬安全红线拦截（" + hits + "），需人工确认")
                    : ("Blocked by hard redline (" + hits + ") — human review required");
            sub = rec.rationale;
        } else if (rec.isShadowEscalate()) {
            fg = Ui.muted(a); bg = Ui.codeBg(a);
            headline = zh ? ("助手评估建议人工确认 · 置信度 " + rec.confidence + "%")
                    : ("Assistant escalated to human · " + rec.confidence + "% confidence");
            sub = rec.rationale;
        } else {
            fg = Ui.muted(a); bg = Ui.codeBg(a);
            headline = AutoApprovalModel.tr(zh, "已撤回并转人工", "Undone · returned to human");
            sub = rec.undoReason;
        }

        slot.box.setBackground(Ui.rounded(bg, stroke, a, 8));
        slot.titleTv.setTextColor(fg);
        slot.titleTv.setText(headline);
        if (sub != null && !sub.trim().isEmpty()) {
            slot.subTv.setText(sub.trim());
            slot.subTv.setVisibility(View.VISIBLE);
        } else {
            slot.subTv.setVisibility(View.GONE);
        }
        if (slot.btnAction != 0) {
            int btnFg = slot.btnAction == 1 ? Ui.danger(a) : Ui.warn(a);
            int btnBg = slot.btnAction == 1 ? Ui.dangerSoft(a) : Ui.warnSoft(a);
            slot.actionBtn.setText(btnText);
            slot.actionBtn.setTextColor(btnFg);
            slot.actionBtn.setBackground(Ui.rounded(btnBg, btnFg, a, 999));
            slot.actionBtn.setVisibility(View.VISIBLE);
        } else {
            slot.actionBtn.setVisibility(View.GONE);
        }
        slot.box.setVisibility(View.VISIBLE);
        return rec.isPendingCooldown();
    }

    private static String cooldownHeadline(Record rec, int sec, boolean zh) {
        if (sec <= 0) {
            return AutoApprovalModel.tr(zh, "正在执行自动批准…", "Executing auto-approval…")
                    + " · " + rec.confidence + "%";
        }
        String t = AutoApprovalModel.formatCooldown(sec, zh);
        return (zh ? ("将在 " + t + " 后自动批准") : ("Auto-approving in " + t)) + " · " + rec.confidence + "%";
    }

    private static ImageView buildMoreIcon(BaseActivity a, Slot slot) {
        ImageView more = new ImageView(a);
        more.setImageResource(R.drawable.ic_web_more);
        more.setColorFilter(Ui.muted(a));
        more.setContentDescription(a.getString(R.string.nav_more));
        int p = Ui.dp(a, 4);
        more.setPadding(p, p, p, p);
        more.setTag(slot);
        Ui.clickable(more, CLICKER);
        return more;
    }

    static void attachFeedCard(
            BaseActivity a, LinearLayout card, LinearLayout footer, LinearLayout moreHost,
            SimpleFeedModel.FeedItem item, Runnable onClick) {
        attachFeedCard(a, card, footer, moreHost, item, onClick, null, "");
    }

    static void attachFeedCard(
            BaseActivity a, LinearLayout card, LinearLayout footer, LinearLayout moreHost,
            SimpleFeedModel.FeedItem item, Runnable onClick,
            View primaryPill, String primaryActionName) {
        if (a == null || card == null || item == null || item.isSession()) return;
        Slot slot = createSlot(a, item.projectId, item, item.uid, onClick, false);
        if (primaryPill instanceof LinearLayout
                && primaryActionName != null && !primaryActionName.isEmpty()) {
            slot.primaryPill = (LinearLayout) primaryPill;
            slot.primaryActionName = primaryActionName;
            slot.primaryOrigBg = ZhihuReviewCardView.zhihuBlueSoft(a);
            slot.primaryBadge = attachActionBadge(a, slot.primaryPill);
        }
        LinearLayout iconTarget = moreHost != null ? moreHost : footer;
        if (iconTarget != null) {
            iconTarget.addView(buildMoreIcon(a, slot),
                    Ui.margins(a, Ui.dp(a, 24), Ui.dp(a, 24), 4, 0, 0, 0));
        }
        int footerIdx = footer != null ? card.indexOfChild(footer) : -1;
        LinearLayout.LayoutParams lp = Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0);
        if (footerIdx >= 0) card.addView(slot.box, footerIdx, lp);
        else card.addView(slot.box, lp);
        card.setTag(R.id.aa_card_slot, slot);
        bindSlot(a, slot, lookupForItem(a.session, item), null);
    }

    static void attachHotRow(
            BaseActivity a, View root, LinearLayout center, LinearLayout metaRow,
            SimpleFeedModel.FeedItem item, Runnable onClick) {
        if (a == null || root == null || center == null || item == null || item.isSession()) return;
        Slot slot = createSlot(a, item.projectId, item, item.uid, onClick, true);
        if (metaRow != null) {
            metaRow.addView(buildMoreIcon(a, slot),
                    Ui.margins(a, Ui.dp(a, 22), Ui.dp(a, 22), 6, 0, 0, 0));
        }
        center.addView(slot.box, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        root.setTag(R.id.aa_card_slot, slot);
        bindSlot(a, slot, lookupForItem(a.session, item), null);
    }

    static void attachCompactFeedCard(
            BaseActivity a, View card, LinearLayout body,
            SimpleFeedModel.FeedItem item, Runnable onClick) {
        if (a == null || card == null || body == null || item == null || item.isSession()) return;
        Slot slot = createSlot(a, item.projectId, item, item.uid, onClick, true);
        body.addView(slot.box, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        card.setTag(R.id.aa_card_slot, slot);
        bindSlot(a, slot, lookupForItem(a.session, item), null);
    }

    static void mountHistoryStrip(
            BaseActivity a, LinearLayout card, String projectId, String uid,
            String outcome, Runnable onChanged) {
        if (a == null || card == null || uid == null || uid.isEmpty()) return;
        String pid = effectivePid(a.session, projectId);
        Slot slot = createSlot(a, pid, null, uid, null, false);
        card.addView(slot.box, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
        Record rec = lookup(a.session, pid, uid);
        if (rec != null) {
            bindSlot(a, slot, rec, onChanged);
            return;
        }
        if (!pid.isEmpty() && CACHE.get(cacheKey(a.session, pid)) == null && !isServerUnsupported(a.session)) {
            fetchProjectsAsync(a, Collections.singleton(pid), false, new FetchTask(2, a, slot, onChanged, pid, false));
        }
    }

    // ------------------------------------------------------------- Feed & Detail controllers

    static final class FeedController implements Runnable {
        private final BaseActivity a;
        private final Runnable onReload, onExpiry;
        private ViewGroup host;
        private boolean running;
        private Runnable pendingExpiry;

        FeedController(BaseActivity a, Runnable onReload) { this(a, onReload, onReload); }

        FeedController(BaseActivity a, Runnable onReload, Runnable onExpiry) {
            this.a = a; this.onReload = onReload; this.onExpiry = onExpiry != null ? onExpiry : onReload;
        }

        void onShow(List<SimpleFeedModel.FeedItem> items, ViewGroup container) { host = container; refresh(items, container); }

        void refresh(List<SimpleFeedModel.FeedItem> items, ViewGroup container) {
            host = container;
            Set<String> pids = collectProjectIds(a.session, items);
            if (!pids.isEmpty()) fetchProjectsAsync(a, pids, true, new FetchTask(5, a, this, null));
        }

        void onPageRendered(ViewGroup container, List<SimpleFeedModel.FeedItem> items) {
            host = container; rebindHost();
            Set<String> pids = collectProjectIds(a.session, items);
            if (!pids.isEmpty()) fetchProjectsAsync(a, pids, false, new FetchTask(5, a, this, null));
        }

        void clearExpiry() { pendingExpiry = null; }

        void stop() {
            running = false; Async.main().removeCallbacks(this);
            if (pendingExpiry != null) { Async.main().removeCallbacks(pendingExpiry); pendingExpiry = null; }
        }

        void clear() { stop(); host = null; }

        void rebindHost() {
            if (host == null || !alive(a)) { stop(); return; }
            List<Slot> slots = new ArrayList<>();
            collectSlots(host, slots);
            boolean anyCooldown = false;
            for (Slot s : slots) {
                Record r = s.feedItem != null ? lookupForItem(a.session, s.feedItem) : lookup(a.session, s.projectId, s.ref);
                if (bindSlot(a, s, r, onReload)) anyCooldown = true;
            }
            if (anyCooldown && !running) { running = true; Async.main().postDelayed(this, 1000L); }
            else if (!anyCooldown) stop();
        }

        @Override
        public void run() {
            if (!running || host == null || !alive(a)) { stop(); return; }
            List<Slot> slots = new ArrayList<>();
            collectSlots(host, slots);
            long now = System.currentTimeMillis();
            boolean zh = isZh(a), anyCooldown = false, needRefresh = false;
            for (Slot s : slots) {
                Record r = s.boundRecord;
                if (r != null && r.isPendingCooldown() && s.box.getVisibility() == View.VISIBLE) {
                    anyCooldown = true;
                    int sec = AutoApprovalModel.remainingCooldownSeconds(r, now);
                    s.titleTv.setText(cooldownHeadline(r, sec, zh));
                    if (sec <= 0 && !s.expiryRefreshScheduled) { s.expiryRefreshScheduled = true; needRefresh = true; }
                }
            }
            if (needRefresh && pendingExpiry == null) { pendingExpiry = new FetchTask(3, a, this, onExpiry); Async.main().postDelayed(pendingExpiry, 1300L); }
            if (anyCooldown) Async.main().postDelayed(this, 1000L); else stop();
        }
    }

    private static Set<String> collectProjectIds(AccountSession s, List<SimpleFeedModel.FeedItem> items) {
        Set<String> pids = new LinkedHashSet<>();
        if (s != null && !s.projectId.isEmpty()) pids.add(s.projectId);
        if (items != null) {
            for (SimpleFeedModel.FeedItem it : items) {
                if (it != null && !it.projectId.isEmpty()) pids.add(it.projectId);
            }
        }
        return pids;
    }

    private static void collectSlots(View v, List<Slot> out) {
        if (v == null) return;
        Object tag = v.getTag(R.id.aa_card_slot);
        if (tag instanceof Slot) out.add((Slot) tag);
        if (v instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) v;
            for (int i = 0; i < vg.getChildCount(); i++) collectSlots(vg.getChildAt(i), out);
        }
    }

    static final class DetailController implements Runnable, View.OnAttachStateChangeListener {
        private final SimpleFeedDetailActivity host;
        private Slot slot;
        private boolean ticking;
        private Runnable pendingExpiry;
        private LinearLayout stickyPrimaryPill;
        private TextView stickyPrimaryBadge;
        private String stickyPrimaryActionName;
        private List<String> decisionOptions;
        private List<LinearLayout> decisionRows;
        private List<TextView> decisionBadges;

        DetailController(SimpleFeedDetailActivity host) {
            this.host = host;
        }

        void loadForDetail() {
            String pid = host.effectiveProjectId();
            if (!pid.isEmpty()) {
                fetchProjectsAsync(host, Collections.singleton(pid), true, new FetchTask(6, host, this, null));
            }
        }

        void mountInto(LinearLayout article) {
            if (article == null) return;
            String pid = host.effectiveProjectId();
            String ref = targetRef();
            if (ref.isEmpty()) return;
            slot = createSlot(host, pid, null, ref, null, false);
            slot.box.addOnAttachStateChangeListener(this);
            article.addView(slot.box, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));
            refreshSlot();
        }

        void bindPrimaryAction(View pill, String actionName) {
            if (pill instanceof LinearLayout && actionName != null && !actionName.isEmpty()) {
                stickyPrimaryPill = (LinearLayout) pill;
                stickyPrimaryActionName = actionName;
                stickyPrimaryBadge = attachActionBadge(host, stickyPrimaryPill);
                applyActionHighlight(host, stickyPrimaryPill, stickyPrimaryBadge,
                        stickyPrimaryActionName, ZhihuReviewCardView.zhihuBlueSoft(host), currentRecord());
            } else {
                clearPrimaryAction();
            }
        }

        void clearPrimaryAction() {
            stickyPrimaryPill = null; stickyPrimaryBadge = null; stickyPrimaryActionName = null;
        }

        void bindDecisionOptions(List<String> options, List<LinearLayout> rows, List<TextView> badges) {
            this.decisionOptions = options; this.decisionRows = rows; this.decisionBadges = badges;
            applyDecisionHighlights(currentRecord());
        }

        void clearDecisionOptions() {
            this.decisionOptions = null; this.decisionRows = null; this.decisionBadges = null;
        }

        private String liveDetailStage() {
            if (host.targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP) {
                String rk = host.loadedReviewGroup != null ? ReviewUi.str(host.loadedReviewGroup, "review_kind") : "";
                return !rk.isEmpty() ? rk : (!host.resolveInitialReviewKind().isEmpty() ? host.resolveInitialReviewKind() : host.initialKind);
            }
            if (host.targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP) {
                return host.isAutoGroupApproval(host.pendingAutoGroupMembers()) ? "approval" : "acceptance";
            }
            JSONObject u = host.loadedUnit;
            if (u != null && "decision".equalsIgnoreCase(u.optString("type", ""))) return "decision";
            String rk = u != null ? u.optString("review_kind", "") : "";
            if (rk.isEmpty() && host.loadedReview != null) rk = host.loadedReview.optString("review_kind", "");
            if (rk.isEmpty()) rk = host.resolveInitialReviewKind();
            return !rk.isEmpty() ? rk : (host.initialKind == null ? "" : host.initialKind);
        }

        Record currentRecord() {
            String pid = host.effectiveProjectId(), fk = liveDetailStage();
            Record rec = lookupChecked(host.session, pid, targetRef(), fk);
            if (rec == null && host.targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP) {
                for (String mUid : host.autoGroupMemberUids) if ((rec = lookupChecked(host.session, pid, mUid, fk)) != null) break;
            }
            if (rec != null && (rec.isPendingCooldown() || "shadow".equals(rec.status))
                    && host.targetKind == SimpleFeedModel.TargetKind.UNIT) {
                if (host.loadedUnit != null) {
                    String st = host.loadedUnit.optString("status", ""), tp = host.loadedUnit.optString("type", "");
                    boolean openDec = "decision".equalsIgnoreCase(tp) && !"done".equalsIgnoreCase(st) && !"abandoned".equalsIgnoreCase(st);
                    if (!openDec && !"review".equalsIgnoreCase(st)) return null;
                } else if (AutoApprovalModel.normalizeReviewStage(fk).isEmpty()) return null;
            }
            return rec;
        }

        private String targetRef() {
            if (host.targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP) return host.reviewGroupId;
            if (host.targetKind == SimpleFeedModel.TargetKind.AUTO_GROUP && !host.autoGroupMemberUids.isEmpty()) return host.autoGroupMemberUids.get(0);
            return host.unitUid;
        }

        private void applyDecisionHighlights(Record rec) {
            if (decisionOptions == null || decisionRows == null || !alive(host)) return;
            String matched = AutoApprovalModel.matchChosenDecisionOption(decisionOptions, rec);
            boolean zh = isZh(host);
            boolean cd = rec != null && rec.isPendingCooldown();
            for (int i = 0; i < decisionOptions.size() && i < decisionRows.size(); i++) {
                LinearLayout row = decisionRows.get(i);
                TextView badge = (decisionBadges != null && i < decisionBadges.size())
                        ? decisionBadges.get(i) : null;
                boolean isMatch = !matched.isEmpty() && matched.equals(decisionOptions.get(i));
                if (isMatch) {
                    int fg = cd ? Ui.semWarn(host) : Ui.accent(host);
                    int bg = cd ? Ui.semWarnBg(host) : Ui.accentSoft(host);
                    row.setBackground(Ui.rounded(bg, fg, host, 8));
                    if (badge != null) {
                        badge.setText(cd
                                ? AutoApprovalModel.tr(zh, "即将自动选择", "Auto-picking")
                                : AutoApprovalModel.tr(zh, "助手预选", "Pre-selected"));
                        badge.setTextColor(fg);
                        badge.setBackground(Ui.rounded(Ui.cardColor(host), fg, host, 999));
                        badge.setVisibility(View.VISIBLE);
                    }
                } else {
                    row.setBackground(Ui.rounded(
                            ZhihuReviewCardView.zhihuSurface(host), Ui.border(host), host, 8));
                    if (badge != null) badge.setVisibility(View.GONE);
                }
            }
        }

        void refreshSlot() {
            if (!alive(host)) return;
            String pid = host.effectiveProjectId();
            Record rec = currentRecord();
            applyActionHighlight(host, stickyPrimaryPill, stickyPrimaryBadge,
                    stickyPrimaryActionName, ZhihuReviewCardView.zhihuBlueSoft(host), rec);
            applyDecisionHighlights(rec);
            if (slot == null) return;
            boolean cd = bindSlot(host, slot, rec, new FetchTask(4, host, null, null, pid, false));
            if (cd && !ticking) {
                ticking = true;
                Async.main().postDelayed(this, 1000L);
            } else if (!cd) {
                stopTick();
            }
        }

        void clearExpiry() { pendingExpiry = null; }

        private void stopTick() {
            ticking = false;
            Async.main().removeCallbacks(this);
            if (pendingExpiry != null) { Async.main().removeCallbacks(pendingExpiry); pendingExpiry = null; }
        }

        @Override public void onViewAttachedToWindow(View v) {}
        @Override public void onViewDetachedFromWindow(View v) { stopTick(); }

        @Override
        public void run() {
            if (!ticking || slot == null || !alive(host)) {
                stopTick();
                return;
            }
            Record r = slot.boundRecord;
            if (r == null || !r.isPendingCooldown()) {
                stopTick();
                return;
            }
            int sec = AutoApprovalModel.remainingCooldownSeconds(r, System.currentTimeMillis());
            slot.titleTv.setText(cooldownHeadline(r, sec, isZh(host)));
            if (sec <= 0 && !slot.expiryRefreshScheduled && pendingExpiry == null) {
                slot.expiryRefreshScheduled = true;
                pendingExpiry = new FetchTask(4, host, this, null, host.effectiveProjectId(), false);
                Async.main().postDelayed(pendingExpiry, 1300L);
            }
            Async.main().postDelayed(this, 1000L);
        }
    }
}
