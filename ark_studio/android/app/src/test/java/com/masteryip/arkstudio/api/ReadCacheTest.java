/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.api;

import org.json.JSONObject;
import org.junit.Test;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.FutureTask;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicLong;
import static org.junit.Assert.*;

public class ReadCacheTest {
    @Test public void copiesAreIndependentAndExpirationAndWritesInvalidate() throws Exception {
        AtomicLong time=new AtomicLong();
        AtomicInteger calls=new AtomicInteger();
        ReadCache cache=new ReadCache(time::get);
        ReadCache.Read read=()->{calls.incrementAndGet();return new JSONObject();};
        cache.get("project-a/unit",10,read).put("changed",true);
        assertFalse(cache.get("project-a/unit",10,read).has("changed"));
        assertEquals(1,calls.get());
        cache.get("project-b/unit",10,read);
        time.set(10);
        cache.get("project-a/unit",10,read);
        cache.clear();
        cache.get("project-a/unit",10,read);
        assertEquals(4,calls.get());
    }

    @Test public void racingRequestsCoalesceAndInvalidatedReadCannotRepopulateCache() throws Exception {
        ReadCache cache=new ReadCache(()->0);
        AtomicInteger calls=new AtomicInteger();
        CountDownLatch started=new CountDownLatch(1),finish=new CountDownLatch(1);
        ReadCache.Read load=()->{
            calls.incrementAndGet();started.countDown();
            try { assertTrue(finish.await(3,TimeUnit.SECONDS)); }
            catch(InterruptedException e){throw new AssertionError(e);}
            return new JSONObject();
        };
        FutureTask<JSONObject> first=new FutureTask<>(()->cache.get("a",100,load));
        FutureTask<JSONObject> second=new FutureTask<>(()->cache.get("a",100,load));
        new Thread(first).start();assertTrue(started.await(1,TimeUnit.SECONDS));
        new Thread(second).start();finish.countDown();first.get();second.get();
        assertEquals(1,calls.get());
        CountDownLatch readStarted=new CountDownLatch(1),allow=new CountDownLatch(1);
        FutureTask<JSONObject> old=new FutureTask<>(()->cache.get("b",100,()->{
            readStarted.countDown();try {allow.await(2,TimeUnit.SECONDS);} catch(InterruptedException e){throw new AssertionError(e);}
            return new JSONObject();
        }));
        new Thread(old).start();assertTrue(readStarted.await(1,TimeUnit.SECONDS));cache.clear();allow.countDown();old.get();
        cache.get("b",100,load);assertEquals(2,calls.get());
    }

    @Test public void queuePermissionsAndFreshReadsBypassCache(){
        for(String path:new String[]{"/api/mobile/session","/api/agent-sessions/s1","/api/agent-sessions/notices",
                "/api/gpu/jobs","/api/me/board?fresh=1","/api/needs/assigned","/api/bootstrap?fresh=1"})assertEquals(0,ReadCache.lifetime(path));
        assertTrue(ReadCache.lifetime("/api/project/overview?graph_limit=32")>0);
        assertEquals(12000,ReadCache.lifetime("/api/me/board"));
    }
}
