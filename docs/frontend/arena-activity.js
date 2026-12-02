// Start once after authenticated application bootstrap.
// Stop on logout or root component cleanup.
// No user IDs, cookies or tokens are read by this script.

export function startArenaActivity(apiBase) {
    let stopped=false;
    let lastSent=0;
    let pending=null;
    let timer=null;

    function stop() {
        stopped=true;
        clearInterval(timer);
        document.removeEventListener("visibilitychange",ping);
        if (pending) pending.abort();
    }

    async function ping() {
        if (stopped || document.hidden || pending ||
            Date.now()-lastSent<60000) return;

        lastSent=Date.now();
        pending=new AbortController();

        try {
            const response=await fetch(
                apiBase.replace(/\/+$/,"")+"/activity/heartbeat",
                {
                    method:"POST",
                    credentials:"include",
                    signal:pending.signal
                }
            );

            if (response.status===401) stop();
        } catch {
            // Analytics failure never blocks the user.
        } finally {
            pending=null;
        }
    }

    timer=setInterval(ping,60000);
    document.addEventListener("visibilitychange",ping);
    ping();

    return stop;
}
