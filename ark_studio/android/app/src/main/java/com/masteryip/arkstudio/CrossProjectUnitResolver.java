/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.UnitLinkHint;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

/**
 * Loads units (and review groups) for {@link SimpleFeedDetailActivity} with transparent
 * cross-project 404 resolution: when a bare UID capsule tapped inside a cross-project session
 * (e.g. a multi-project weekly report in {@link RunActivity}) is not in the initial project, probes
 * context-hinted projects first and then accessible projects without switching the active project
 * (T-0478).
 */
final class CrossProjectUnitResolver {
    static final String EXTRA_HINT_PROJECT_IDS = "hint_project_ids";
    static final String EXTRA_ANCHOR = "anchor";
    private static final int MAX_FALLBACK_PROBES = 24;

    private CrossProjectUnitResolver() {}

    /** Attaches optional anchor &amp; context-hinted project IDs to a detail navigation Intent. */
    static Intent attachNavigationExtras(Intent in, String anchor, List<String> hintProjectIds) {
        if (in == null) return null;
        if (anchor != null && !anchor.trim().isEmpty()) {
            in.putExtra(EXTRA_ANCHOR, anchor.trim());
        }
        if (hintProjectIds != null && !hintProjectIds.isEmpty()) {
            in.putStringArrayListExtra(EXTRA_HINT_PROJECT_IDS, new ArrayList<>(hintProjectIds));
        }
        return in;
    }

    static final class CandidateMatch {
        final String projectId;
        final String projectName;
        final JSONObject unit;

        CandidateMatch(String projectId, String projectName, JSONObject unit) {
            this.projectId = projectId;
            this.projectName = (projectName == null || projectName.trim().isEmpty())
                    ? projectId : projectName.trim();
            this.unit = unit;
        }
    }

    private static final class Resolution {
        JSONObject unit;
        JSONObject review;
        String resolvedProjectId = "";
        String resolvedProjectName = "";
        boolean rebound;
        boolean notFound;
        List<CandidateMatch> ambiguous = Collections.emptyList();
    }

    /** Loads a unit in its initial project, falling back across accessible projects on HTTP 404. */
    static void loadUnitWithFallback(
            SimpleFeedDetailActivity host, int ticket, String requestedUid) {
        final String initialPid = host.effectiveProjectId();
        final String initialPname = host.targetProjectName;
        final List<String> hints = readHintProjectIds(host.getIntent());

        Async.run(host, () -> {
            Resolution res = new Resolution();
            ArkClient primaryClient = (!initialPid.isEmpty() && !initialPid.equals(host.session.projectId))
                    ? host.api.forProject(initialPid).copyWithTimeouts(8000, 15000)
                    : host.api.copyWithTimeouts(8000, 15000);

            Future<JSONObject> reviewFut = SimpleFeedCache.submit(() -> {
                try {
                    return primaryClient.get("/api/units/" + ArkClient.enc(requestedUid) + "/review");
                } catch (ApiException ignored) {
                    return null;
                }
            });

            ApiException primary404 = null;
            try {
                JSONObject resp = primaryClient.get("/api/units/" + ArkClient.enc(requestedUid));
                JSONObject unit = extractMatchingUnit(resp, requestedUid);
                if (unit != null) {
                    DetailScopeStrip.enrichParentUnitsForScope(primaryClient, unit);
                    res.unit = unit;
                    res.resolvedProjectId = initialPid;
                    res.resolvedProjectName = initialPname;
                    rememberMarkers(host, initialPid, requestedUid, unit);
                    res.review = awaitReview(reviewFut);
                    return res;
                }
            } catch (ApiException e) {
                if (e.getStatus() == 404) {
                    primary404 = e;
                } else {
                    reviewFut.cancel(true);
                    throw e;
                }
            }
            reviewFut.cancel(true);

            // Primary project returned 404 (or empty): try cross-project fallback.
            if (primary404 == null && res.unit == null) {
                res.notFound = true;
                return res;
            }
            resolveUnitAcrossProjects(host, initialPid, requestedUid, hints, res);
            return res;
        }, res -> {
            if (ticket != host.getLoadGeneration()) return;
            host.doneRefreshing();
            host.detailLoadAttempted = true;
            if (res.unit != null) {
                if (res.rebound && !res.resolvedProjectId.isEmpty()) {
                    rebindHostProject(host, res.resolvedProjectId, res.resolvedProjectName);
                }
                host.onUnitResolved(res.unit, res.review);
                return;
            }
            if (!res.ambiguous.isEmpty()) {
                host.renderPreviewOrReviewGroup();
                showAmbiguousProjectPicker(host, requestedUid, res.ambiguous);
                return;
            }
            host.renderPreviewOrReviewGroup();
            if (res.notFound) {
                host.toast(host.getString(R.string.simple_unit_not_found, requestedUid));
            }
        }, error -> {
            if (ticket != host.getLoadGeneration()) return;
            host.doneRefreshing();
            host.detailLoadAttempted = true;
            if (error.isSignedOut()) {
                host.signedOut();
                return;
            }
            host.renderPreviewOrReviewGroup();
            if (error.getStatus() == 404) {
                host.toast(host.getString(R.string.simple_unit_not_found, requestedUid));
            }
        });
    }

    /**
     * Resolves a Review Group ({@code RG-n}) across hinted and accessible projects when the initial
     * project returned HTTP 404. Returns a {@code CandidateMatch} wrapping the review group JSON,
     * or {@code null} if not found.
     */
    static CandidateMatch resolveReviewGroupOn404(
            SimpleFeedDetailActivity host, String initialPid, String requestedRgId) {
        List<String> hints = readHintProjectIds(host.getIntent());
        Map<String, String> projectNames = fetchAccessibleProjectNames(host);
        List<String> candidates = UnitLinkHint.orderCandidateProjects(
                initialPid, hints, new ArrayList<>(projectNames.keySet()));
        int limit = Math.min(candidates.size(), MAX_FALLBACK_PROBES);
        for (int i = 0; i < limit; i++) {
            String pid = candidates.get(i);
            try {
                ArkClient c = host.api.forProject(pid).copyWithTimeouts(4000, 6000);
                JSONObject resp = c.get("/api/reviews/" + ArkClient.enc(requestedRgId));
                JSONObject rg = resp == null ? null : resp.optJSONObject("review");
                if (rg == null && resp != null && (resp.has("members") || resp.has("id"))) rg = resp;
                if (rg != null) {
                    return new CandidateMatch(pid, projectNames.get(pid), rg);
                }
            } catch (ApiException ignored) {}
        }
        return null;
    }

    static void rebindHostProject(
            SimpleFeedDetailActivity host, String projectId, String projectName) {
        String cleanId = projectId == null ? "" : projectId.trim();
        if (cleanId.isEmpty()) return;
        String cleanName = (projectName == null || projectName.trim().isEmpty())
                ? cleanId : projectName.trim();
        host.targetProjectId = cleanId;
        host.targetProjectName = cleanName;
        host.api = host.api.forProject(cleanId);
        if (host.titleView != null) {
            host.titleView.setText(cleanName);
        }
    }

    private static void resolveUnitAcrossProjects(
            SimpleFeedDetailActivity host,
            String initialPid,
            String requestedUid,
            List<String> hints,
            Resolution out) {
        Map<String, String> projectNames = fetchAccessibleProjectNames(host);

        // 1. Probe context-hinted projects first in priority order (single fast hit on screenshot case).
        for (String hintPid : UnitLinkHint.orderCandidateProjects(initialPid, hints, Collections.emptyList())) {
            JSONObject unit = tryFetchUnit(host.api, hintPid, requestedUid);
            if (unit != null) {
                String name = projectNames.containsKey(hintPid) ? projectNames.get(hintPid) : hintPid;
                finishSingleMatch(host, hintPid, name, requestedUid, unit, out);
                return;
            }
        }

        // 2. Probe remaining accessible projects in bounded parallel futures (never nested inside POOL).
        List<String> remaining = UnitLinkHint.orderCandidateProjects(
                initialPid, hints, new ArrayList<>(projectNames.keySet()));
        List<String> toProbe = new ArrayList<>();
        for (String pid : remaining) {
            if (hints != null && hints.contains(pid)) continue;
            toProbe.add(pid);
            if (toProbe.size() >= MAX_FALLBACK_PROBES) break;
        }
        if (toProbe.isEmpty()) {
            out.notFound = true;
            return;
        }

        List<Future<CandidateMatch>> futures = new ArrayList<>(toProbe.size());
        for (String pid : toProbe) {
            final String candPid = pid;
            final String candName = projectNames.get(candPid);
            futures.add(SimpleFeedCache.submit(() -> {
                JSONObject unit = tryFetchUnit(host.api, candPid, requestedUid);
                return unit == null ? null : new CandidateMatch(candPid, candName, unit);
            }));
        }

        List<CandidateMatch> matches = new ArrayList<>();
        for (Future<CandidateMatch> fut : futures) {
            try {
                CandidateMatch m = fut.get(6, TimeUnit.SECONDS);
                if (m != null) matches.add(m);
            } catch (TimeoutException ignored) {
                fut.cancel(true);
            } catch (Exception ignored) {
                fut.cancel(true);
            }
        }

        if (matches.isEmpty()) {
            out.notFound = true;
        } else if (matches.size() == 1) {
            CandidateMatch hit = matches.get(0);
            finishSingleMatch(host, hit.projectId, hit.projectName, requestedUid, hit.unit, out);
        } else {
            out.ambiguous = matches;
        }
    }

    private static void finishSingleMatch(
            SimpleFeedDetailActivity host,
            String projectId,
            String projectName,
            String requestedUid,
            JSONObject unit,
            Resolution out) {
        out.unit = unit;
        out.resolvedProjectId = projectId;
        out.resolvedProjectName = (projectName == null || projectName.isEmpty()) ? projectId : projectName;
        out.rebound = true;
        rememberMarkers(host, projectId, requestedUid, unit);
        ArkClient scoped = host.api.forProject(projectId).copyWithTimeouts(4000, 6000);
        DetailScopeStrip.enrichParentUnitsForScope(scoped, unit);
        try {
            out.review = scoped.get("/api/units/" + ArkClient.enc(requestedUid) + "/review");
        } catch (ApiException ignored) {}
    }

    private static void showAmbiguousProjectPicker(
            SimpleFeedDetailActivity host,
            String requestedUid,
            List<CandidateMatch> matches) {
        if (host.isFinishing() || host.isDestroyed()) return;
        ActionSheet.Builder sheet = ActionSheet.with(host)
                .title(host.getString(R.string.simple_unit_pick_project, requestedUid));
        for (CandidateMatch m : matches) {
            String unitTitle = ReviewUi.str(m.unit, "title");
            String label = unitTitle.isEmpty() ? m.projectName : (m.projectName + " · " + unitTitle);
            sheet.add(ActionSheet.Item.of(
                    m.projectId,
                    label,
                    R.drawable.ic_web_folder,
                    1,
                    () -> {
                        rebindHostProject(host, m.projectId, m.projectName);
                        host.onUnitResolved(m.unit, null);
                        host.reload();
                    }));
        }
        sheet.show();
    }

    private static JSONObject tryFetchUnit(ArkClient baseApi, String projectId, String uid) {
        try {
            ArkClient c = baseApi.forProject(projectId).copyWithTimeouts(4000, 6000);
            return extractMatchingUnit(c.get("/api/units/" + ArkClient.enc(uid)), uid);
        } catch (ApiException ignored) {
            return null;
        }
    }

    private static JSONObject extractMatchingUnit(JSONObject resp, String requestedUid) {
        JSONObject unit = resp == null ? null : resp.optJSONObject("unit");
        if (unit == null) return null;
        String returnedUid = ReviewUi.str(unit, "uid");
        if (!returnedUid.isEmpty() && !returnedUid.equalsIgnoreCase(requestedUid)) return null;
        return unit;
    }

    private static Map<String, String> fetchAccessibleProjectNames(SimpleFeedDetailActivity host) {
        Map<String, String> map = new LinkedHashMap<>();
        try {
            JSONObject resp = host.api.copyWithTimeouts(5000, 8000).get("/api/projects");
            JSONArray arr = resp == null ? null : resp.optJSONArray("projects");
            if (arr != null) {
                for (int i = 0; i < arr.length(); i++) {
                    JSONObject p = arr.optJSONObject(i);
                    if (p == null) continue;
                    String id = p.optString("id", "").trim();
                    String name = p.optString("name", "").trim();
                    if (!id.isEmpty()) map.put(id, name.isEmpty() ? id : name);
                }
            }
        } catch (ApiException ignored) {}
        return map;
    }

    private static JSONObject awaitReview(Future<JSONObject> reviewFut) {
        try {
            return reviewFut.get(5, TimeUnit.SECONDS);
        } catch (TimeoutException ignored) {
            reviewFut.cancel(true);
            return null;
        } catch (Exception ignored) {
            reviewFut.cancel(true);
            return null;
        }
    }

    private static void rememberMarkers(
            SimpleFeedDetailActivity host, String projectId, String uid, JSONObject unit) {
        List<String> tags = com.masteryip.arkstudio.model.NodeMarkers.tagsFromJson(unit);
        MarkerPickerSheet.rememberTags(projectId, uid, tags);
        MarkerPickerSheet.discoverFoldersFromTags(host, tags);
    }

    private static List<String> readHintProjectIds(Intent in) {
        if (in == null) return Collections.emptyList();
        ArrayList<String> raw = in.getStringArrayListExtra(EXTRA_HINT_PROJECT_IDS);
        return raw == null ? Collections.emptyList() : raw;
    }
}
