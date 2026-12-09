// Activity tracking is independent of gameplay.
export function startArenaActivity(apiBase, env=globalThis) {
    const doc=env.document;

    let stopped=false;
    let lastSent=-Infinity;
    let pending=null;
    let timer=null;

    function stop() {
        if (stopped) return;

        stopped=true;

        if (timer!==null) {
            env.clearInterval(timer);
            timer=null;
        }

        doc.removeEventListener("visibilitychange",ping);

        if (pending) pending.abort();
    }

    async function ping() {
        const now=env.Date.now();

        if (
            stopped ||
            doc.hidden ||
            pending ||
            now-lastSent<60000
        ) return;

        lastSent=now;
        pending=new AbortController();

        try {
            const response=await env.fetch(
                apiBase.replace(/\/+$/,"")+
                "/activity/heartbeat",
                {
                    method:"POST",
                    credentials:"include",
                    signal:pending.signal
                }
            );

            if (response.status===401) stop();

        } catch {
            // Analytics failures must never interrupt gameplay.
        } finally {
            pending=null;
        }
    }

    timer=env.setInterval(ping,60000);

    doc.addEventListener("visibilitychange",ping);

    ping();

    return stop;
}

// Synchronize tracking with authenticated account state.
// Repeated rendering must not create additional timers.
export function createActivityLifecycle(start) {
    let owner=null;
    let cleanup=null;

    function stop() {
        const previous=cleanup;

        owner=null;
        cleanup=null;

        previous?.();
    }

    function sync(userId) {
        const next=userId||null;

        if (next===owner) return;

        stop();

        if (next) {
            owner=next;
            cleanup=start();
        }
    }

    return {sync,stop};
}
