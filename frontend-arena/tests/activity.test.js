import test from "node:test";
import assert from "node:assert/strict";

import {
    startArenaActivity,
    createActivityLifecycle
} from "../src/activity.js";

const flush=()=>new Promise(resolve=>queueMicrotask(resolve));

function fixture() {
    let now=100000;
    let timer=null;
    let listener=null;
    let status=204;
    let offline=false;

    const calls=[];

    const env={
        Date:{now:()=>now},

        document:{
            hidden:false,

            addEventListener(name,fn) {
                listener=fn;
            },

            removeEventListener(name,fn) {
                if (listener===fn) listener=null;
            }
        },

        setInterval(fn,ms) {
            assert.equal(ms,60000);
            timer=fn;
            return 1;
        },

        clearInterval() {
            timer=null;
        },

        async fetch(url,options) {
            calls.push({url,options});

            if (offline) throw Error("Network unavailable");

            return {status};
        }
    };

    return {
        env,
        calls,

        advance(ms) {
            now+=ms;
            timer?.();
        },

        visibility(hidden) {
            env.document.hidden=hidden;
            listener?.();
        },

        setStatus(value) {
            status=value;
        },

        setOffline(value) {
            offline=value;
        },

        running() {
            return timer!==null;
        }
    };
}

test("authenticated lifecycle prevents duplicate timers",()=>{
    let starts=0;
    let stops=0;

    const lifecycle=createActivityLifecycle(()=>{
        starts++;
        return ()=>stops++;
    });

    lifecycle.sync(null);
    assert.equal(starts,0);

    lifecycle.sync("user-a");
    lifecycle.sync("user-a");
    lifecycle.sync("user-a");

    assert.equal(starts,1);
    assert.equal(stops,0);

    lifecycle.sync("user-b");

    assert.equal(starts,2);
    assert.equal(stops,1);

    lifecycle.sync(null);

    assert.equal(stops,2);

    lifecycle.stop();

    assert.equal(stops,2);
});

test("heartbeat interval, visibility and cleanup",async()=>{
    const f=fixture();

    const stop=startArenaActivity(
        "https://example.test/",
        f.env
    );

    await flush();

    assert.equal(f.calls.length,1);

    assert.equal(
        f.calls[0].url,
        "https://example.test/activity/heartbeat"
    );

    assert.equal(f.calls[0].options.method,"POST");
    assert.equal(f.calls[0].options.credentials,"include");

    f.advance(30000);
    await flush();

    assert.equal(f.calls.length,1);

    f.advance(30000);
    await flush();

    assert.equal(f.calls.length,2);

    f.visibility(true);
    f.advance(60000);
    await flush();

    assert.equal(f.calls.length,2);

    f.visibility(false);
    await flush();

    assert.equal(f.calls.length,3);

    stop();

    assert.equal(f.running(),false);

    f.advance(60000);
    await flush();

    assert.equal(f.calls.length,3);
});

test("HTTP 401 stops activity tracking",async()=>{
    const f=fixture();

    f.setStatus(401);

    startArenaActivity(
        "https://example.test",
        f.env
    );

    await flush();

    assert.equal(f.calls.length,1);
    assert.equal(f.running(),false);

    f.advance(60000);
    await flush();

    assert.equal(f.calls.length,1);
});

test("analytics network failure does not stop future heartbeats",async()=>{
    const f=fixture();

    f.setOffline(true);

    const stop=startArenaActivity(
        "https://example.test",
        f.env
    );

    await flush();

    assert.equal(f.calls.length,1);
    assert.equal(f.running(),true);

    f.setOffline(false);
    f.advance(60000);

    await flush();

    assert.equal(f.calls.length,2);

    stop();
});
