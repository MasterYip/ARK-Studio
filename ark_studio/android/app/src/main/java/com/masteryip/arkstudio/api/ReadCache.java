/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.api;

import org.json.JSONException;
import org.json.JSONObject;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.FutureTask;

/** Short-lived copies of project read models, shared between native workspaces. */
final class ReadCache {
    interface Read { JSONObject load() throws ApiException; }
    interface Clock { long now(); }
    private static final int MAX_CHARS=4*1024*1024;
    private static final int MAX_ENTRY=MAX_CHARS/2;
    private final Clock clock;
    private final LinkedHashMap<String,Entry> entries = new LinkedHashMap<>(32,.75f,true);
    private final Map<String,FutureTask<Load>> flights = new HashMap<>();
    private long generation;
    private int chars;
    private static final class Entry {
        final String json;
        final long at;
        Entry(String json,long at){this.json=json;this.at=at;}
    }
    private static final class Load {
        final JSONObject original;
        final String snapshot;
        Load(JSONObject original) {
            this.original = original;
            snapshot = original.toString();
        }
    }

    ReadCache(Clock clock){this.clock=clock;}

    // Like the Web client, only explicit read models qualify. Auth, alerts, live session
    // detail/notices, steer queues, device/GPU leases, downloads and mutations always reach the server.
    static long lifetime(String path) {
        if (path.contains("fresh=1") || path.contains("no_cache=")) return 0;
        String route=path.split("\\?",2)[0];
        switch(route) {
            case "/api/bootstrap": case "/api/project/overview": case "/api/project/support":
                return 15000;
            case "/api/me/board":
                return 12000;
            case "/api/project": case "/api/units": case "/api/units/batch":
            case "/api/graph/snapshot": case "/api/graph/bodies": case "/api/graph":
            case "/api/topics": case "/api/timeline": case "/api/projects":
                return 8000;
            case "/api/agent-sessions":
                return 5000;
            case "/api/me": case "/api/project/settings": case "/api/project/branches":
            case "/api/skills/setup/state": case "/api/project/assignees": case "/api/workspace/info":
                return 15000;
            default:
                return route.matches("/api/units/[A-Za-z]+-[0-9]+(?:/members|/review)?") ? 8000 : 0;
        }
    }

    synchronized void clear() {
        generation++;
        entries.clear();
        flights.clear();
        chars=0;
    }

    private synchronized void remember(long requestGeneration,String key,String value) {
        if(generation!=requestGeneration || value.length()>MAX_ENTRY)return;
        Entry previous=entries.put(key,new Entry(value,clock.now()));
        chars+=value.length()-(previous==null?0:previous.json.length());
        while(chars>MAX_CHARS || entries.size()>120) {
            String oldest=entries.keySet().iterator().next();
            chars-=entries.remove(oldest).json.length();
        }
    }

    JSONObject get(String key,long ttl,Read read)throws ApiException {
        FutureTask<Load> task;
        boolean leader;
        String hit=null;
        synchronized(this) {
            Entry entry=entries.get(key);
            if(entry!=null && clock.now()-entry.at<ttl)hit=entry.json;
            task=flights.get(key);
            leader=hit==null && task==null;
            if(leader) {
                long expectedGeneration=generation;
                task=new FutureTask<>(()->{
                    Load value = new Load(read.load());
                    remember(expectedGeneration,key,value.snapshot);
                    return value;
                });
                flights.put(key,task);
            }
        }
        try {
            if(hit!=null)return new JSONObject(hit);
            if(leader)task.run();
            Load value = task.get();
            return leader ? value.original : new JSONObject(value.snapshot);
        } catch(InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new ApiException(0,ApiException.NETWORK,"Interrupted while reading workspace",0,e);
        } catch(ExecutionException e) {
            if(e.getCause() instanceof ApiException)throw (ApiException)e.getCause();
            throw new ApiException(0,ApiException.NETWORK,"Workspace request failed",0,e.getCause());
        } catch(JSONException e) {
            throw new ApiException(0,"INVALID_JSON","Invalid workspace response",0,e);
        } finally {
            if(leader)synchronized(this){flights.remove(key,task);}
        }
    }
}
