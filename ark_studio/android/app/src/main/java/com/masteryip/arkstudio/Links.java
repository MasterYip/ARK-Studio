/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;

import com.masteryip.arkstudio.data.LinkPolicy;
import com.masteryip.arkstudio.model.ReviewNote;
import com.masteryip.arkstudio.model.UnitLinkHint;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** Decides where a link from a native screen opens. */
final class Links {
    private static final Pattern MEDIA_RAW = Pattern.compile("/api/(?:agent/v1/)?media/(\\d+)/raw");
    private static final Pattern UNIT_REF = Pattern.compile("^(?:unit:)?(?:(prj_[A-Za-z0-9]+)/)?([A-Z]{1,6}-\\d{1,8})$");
    private static final Pattern SESSION_REF = Pattern.compile("^(?:session:)?(s_\\d{14}[0-9a-f]{6})$");

    private Links() {
    }

    /** Absolute URL for a server-relative path. */
    static String absolute(BaseActivity a, String href) {
        if (href == null) return "";
        String value = href.trim();
        if (value.startsWith("http://") || value.startsWith("https://")) return value;
        String base = a.session.serverUrl.endsWith("/") ? a.session.serverUrl : a.session.serverUrl + "/";
        while (value.startsWith("/")) value = value.substring(1);
        return base + value;
    }

    private static final class Opener implements com.masteryip.arkstudio.ui.MarkdownView.LinkHandler {
        private final BaseActivity a;
        Opener(BaseActivity a) { this.a = a; }
        @Override public void open(String href) { Links.open(a, href); }
    }

    static com.masteryip.arkstudio.ui.MarkdownView.LinkHandler opener(BaseActivity a) {
        return new Opener(a);
    }

    private static final class ReloadDone<T> implements com.masteryip.arkstudio.ui.Async.Done<T>, Runnable {
        private final BaseActivity a;
        private final boolean refresh;
        ReloadDone(BaseActivity a, boolean refresh) { this.a = a; this.refresh = refresh; }
        @Override public void ok(T value) { run(); }
        @Override public void run() { if (refresh) a.refreshNow(); else a.reload(); }
    }

    static <T> com.masteryip.arkstudio.ui.Async.Done<T> reloadDone(BaseActivity a) {
        return new ReloadDone<>(a, false);
    }

    static Runnable reloadRun(BaseActivity a) {
        return new ReloadDone<>(a, false);
    }

    static Runnable refreshRun(BaseActivity a) {
        return new ReloadDone<>(a, true);
    }

    static void open(BaseActivity a, String href) {
        open(a, href, "", Collections.emptyList());
    }

    /** Opens a link while extracting nearby {@code prj_...} hints from surrounding message text (T-0478). */
    static void openWithContext(BaseActivity a, String href, String contextText) {
        UnitLinkHint.Extraction ext = UnitLinkHint.analyze(contextText, href);
        open(a, href, ext.preferredProjectId, ext.fallbackProjectIds);
    }

    static void open(BaseActivity a, String href, String preferredProjectId, List<String> fallbackProjectIds) {
        if (href == null || href.trim().isEmpty()) return;
        String value = href.trim();
        String scopedPid = a.activeMediaProjectId();
        if (scopedPid == null || scopedPid.trim().isEmpty()) scopedPid = a.session.projectId;
        String scopedPname = scopedPid.equals(a.session.projectId) ? a.session.projectName : scopedPid;

        if (value.matches("media:[0-9]{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?")) {
            ReviewNote.Anchor media = ReviewNote.parse(value);
            if (media == null) return;
            String path = "/api/media/" + media.media + "/raw";
            if (media.start >= 0) {
                a.startActivity(MediaActivity.intent(a, a.api.url(path), value, "video", scopedPid)
                        .putExtra(MediaActivity.EXTRA_START_MS, (int) Math.round(media.start * 1000))
                        .putExtra(MediaActivity.EXTRA_END_MS, media.end < 0 ? 0 : (int) Math.round(media.end * 1000)));
            } else {
                a.startActivity(AttachmentActivity.intent(a, path, "media-" + media.media, scopedPid));
            }
            return;
        }
        Matcher sessionMatch = SESSION_REF.matcher(value);
        if (sessionMatch.matches()) {
            String sid = sessionMatch.group(1);
            SimpleFeedPage.openAuthorDialog(a, scopedPid, scopedPname, sid, "", sid);
            return;
        }
        if (value.toLowerCase(java.util.Locale.ROOT).startsWith("task:")) {
            ExternalLinks.filePath(a, value);
            return;
        }
        String unitRef = value.startsWith("unit:") ? value.substring(5) : value;
        int hash = unitRef.indexOf('#');
        String baseRef = hash > 0 ? unitRef.substring(0, hash) : unitRef;
        String anchor = hash > 0 ? android.net.Uri.decode(unitRef.substring(hash + 1)) : null;
        Matcher unit = UNIT_REF.matcher(baseRef);
        if (unit.matches()) {
            String crossProject = unit.group(1) == null ? "" : unit.group(1).trim();
            String ref = unit.group(2);
            String pref = preferredProjectId == null ? "" : preferredProjectId.trim();
            String destPid = !crossProject.isEmpty() ? crossProject
                    : (!pref.isEmpty() ? pref : scopedPid);
            String destPname = destPid.equals(a.session.projectId) ? a.session.projectName : destPid;
            List<String> hints = mergeHints(destPid, scopedPid, fallbackProjectIds);
            if (SimpleFeedDetailActivity.isReviewGroupRef(ref)) {
                Intent rgIn = SimpleFeedDetailActivity.intentForReviewGroup(
                        a, destPid, destPname, ref, ref, "");
                CrossProjectUnitResolver.attachNavigationExtras(rgIn, anchor, hints);
                a.startActivity(rgIn);
                return;
            }
            if (UiModeStore.isSimpleMode(a, a.session)) {
                Intent simpleIn = SimpleFeedDetailActivity.intentForUnit(
                        a, destPid, destPname, ref, ref, "");
                CrossProjectUnitResolver.attachNavigationExtras(simpleIn, anchor, hints);
                a.startActivity(simpleIn);
                return;
            }
            if (!destPid.isEmpty() && !destPid.equals(a.session.projectId)) {
                a.openProjectDestination(destPid, destPname, anchor != null
                        ? NodeActivity.intent(a, ref, anchor)
                        : NodeActivity.intent(a, ref));
            } else {
                a.startActivity(anchor != null
                        ? NodeActivity.intent(a, ref, anchor)
                        : NodeActivity.intent(a, ref));
            }
            return;
        }
        if (value.startsWith("#")) {
            if (value.startsWith("#/")) {
                if (!WorkspaceMenu.follow(a,value)) a.toast(a.getString(R.string.route_unknown,value));
            } else if (a instanceof NodeActivity) {
                ((NodeActivity) a).scrollToAnchor(android.net.Uri.decode(value.substring(1)));
            }
            return;
        }
        String scheme = LinkPolicy.scheme(value);
        if (scheme.isEmpty() && !value.startsWith("/") && !value.startsWith("#") && !value.startsWith("?")) {
            String bareWeb = com.masteryip.arkstudio.model.Markdown.standaloneWebUrl(value);
            if (!bareWeb.isEmpty()) {
                value = bareWeb;
                scheme = LinkPolicy.scheme(value);
            }
        }
        if (!scheme.isEmpty() && !"http".equals(scheme) && !"https".equals(scheme)) {
            // mailto: to a mail app, file: shows the path, other schemes are dropped.
            ExternalLinks.handle(a, value, LinkPolicy.decide(value, true, a.session.serverUrl));
            return;
        }
        String url = absolute(a, value);
        if (LinkPolicy.decide(url, true, a.session.serverUrl) == LinkPolicy.Action.STAY) {
            android.net.Uri uri=android.net.Uri.parse(url);
            String path=uri.getEncodedPath();
            if(path==null) path="/";
            String prefix=android.net.Uri.parse(a.session.serverUrl).getEncodedPath();
            if(prefix!=null && !prefix.equals("/")) {
                prefix=prefix.replaceFirst("/+$","");
                if(path.startsWith(prefix+"/")) path=path.substring(prefix.length());
            }
            String project=uri.getQueryParameter("project");
            if(project==null||project.isEmpty()) project=scopedPid;
            String projectName = project.equals(a.session.projectId) ? a.session.projectName : project;
            Matcher media=MEDIA_RAW.matcher(path);
            if(media.matches()) {
                String id=media.group(1);
                a.startActivity(AttachmentActivity.intent(a,"/api/media/"+id+"/raw","media-"+id,project));
                return;
            }
            Matcher reviewPath = Pattern.compile("^/api/(?:agent/v1/)?reviews/([^/]+)/?$").matcher(path);
            if (reviewPath.matches()) {
                String rgRef = android.net.Uri.decode(reviewPath.group(1));
                Intent rgIn = SimpleFeedDetailActivity.intentForReviewGroup(a, project, projectName, rgRef, rgRef, "");
                CrossProjectUnitResolver.attachNavigationExtras(rgIn, uri.getFragment(),
                        mergeHints(project, scopedPid, fallbackProjectIds));
                a.startActivity(rgIn);
                return;
            }
            Matcher item=Pattern.compile("^/api/(?:agent/v1/)?units/([^/]+)/?$").matcher(path);
            String ref=item.matches()?android.net.Uri.decode(item.group(1)):uri.getQueryParameter("unit");
            if(ref!=null && UNIT_REF.matcher(ref).matches()) {
                List<String> hints = mergeHints(project, scopedPid, fallbackProjectIds);
                if (SimpleFeedDetailActivity.isReviewGroupRef(ref)) {
                    Intent rgIn = SimpleFeedDetailActivity.intentForReviewGroup(a, project, projectName, ref, ref, "");
                    CrossProjectUnitResolver.attachNavigationExtras(rgIn, uri.getFragment(), hints);
                    a.startActivity(rgIn);
                    return;
                }
                if (UiModeStore.isSimpleMode(a, a.session)) {
                    Intent simpleIn = SimpleFeedDetailActivity.intentForUnit(a, project, projectName, ref, ref, "");
                    CrossProjectUnitResolver.attachNavigationExtras(simpleIn, uri.getFragment(), hints);
                    a.startActivity(simpleIn);
                    return;
                }
                a.openProjectDestination(project,projectName,NodeActivity.intent(a,ref,uri.getFragment()));return;
            }
            String target=uri.getQueryParameter("path");
            if(path.startsWith("/api/workspace/") && target!=null) {
                a.openProjectDestination(project,project,WorkspaceFilesActivity.intent(a).putExtra("path",target)
                        .putExtra("preview",!path.endsWith("/tree")));return;
            }
            if(path.startsWith("/api/") || !(path.equals("/")||path.isEmpty()||path.endsWith("/index.html"))) {
                String key=path+(uri.getEncodedQuery()==null?"":"?"+uri.getEncodedQuery());
                String name=uri.getLastPathSegment();a.openProjectDestination(project,project,
                        AttachmentActivity.intent(a,key,name==null?"ARK":name));return;
            }
            String route=uri.getEncodedFragment();
            if(route==null) route=uri.getQueryParameter("view");
            if(route==null || route.isEmpty()) route="/home";
            if(!WorkspaceMenu.follow(a,"#"+(route.startsWith("/")?route:"/"+route),project)) a.toast(a.getString(R.string.route_unknown,route));
            return;
        }
        external(a, url);
    }

    /** Other origins always go to the system browser, never into the signed-in WebView. */
    static void external(BaseActivity a, String url) {
        ExternalLinks.browser(a, url);
    }

    private static List<String> mergeHints(String destPid, String scopedPid, List<String> extras) {
        Set<String> set = new LinkedHashSet<>();
        if (scopedPid != null && !scopedPid.trim().isEmpty() && !scopedPid.trim().equals(destPid)) {
            set.add(scopedPid.trim());
        }
        if (extras != null) {
            for (String p : extras) {
                if (p != null && !p.trim().isEmpty() && !p.trim().equals(destPid)) {
                    set.add(p.trim());
                }
            }
        }
        return set.isEmpty() ? Collections.emptyList() : new ArrayList<>(set);
    }
}
