package discord6i

import (
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// Browser navigation receives a static, secret-free confirmation. API clients
// keep the original JSON contract. This runs only after the existing link succeeds.
func wantsOAuthHTML(accept string) bool {
	for _, part := range strings.Split(accept, ",") {
		media, params, err := mime.ParseMediaType(strings.TrimSpace(part))
		if err != nil || media != "text/html" {
			continue
		}
		if q, ok := params["q"]; ok {
			n, err := strconv.ParseFloat(q, 64)
			if err != nil || !(n > 0 && n <= 1) {
				continue
			}
		}
		return true
	}
	return false
}

func oauthLinked(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Add("Vary", "Accept")
	if !wantsOAuthHTML(r.Header.Get("Accept")) {
		reply(w, 200, map[string]string{"status": "linked", "next": "Return to your Arena room and check Discord access."})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(oauthLinkedPage))
}

const oauthLinkedPage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Discord linked | ARENA</title><style>
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;background:#101217;color:#f5f5f7;font:16px/1.6 system-ui,sans-serif;padding:24px}.card{width:min(100%,480px);background:#191c23;border:1px solid #343944;border-top:3px solid #d9ae64;border-radius:14px;padding:clamp(24px,5vw,44px)}.brand{letter-spacing:.24em;font-size:13px;font-weight:800;color:#d9ae64}.check{margin-top:30px;width:48px;height:48px;border:1px solid #65bfa1;border-radius:50%;display:grid;place-items:center;color:#8be3bf;font-size:26px}h1{font-size:clamp(25px,5vw,34px);line-height:1.15;margin:18px 0 12px}p{color:#bfc5d0;margin:0 0 16px}.next{border-top:1px solid #343944;padding-top:18px;margin-top:26px;color:#f5f5f7}a{color:#f2cb88;text-underline-offset:4px}a:focus-visible{outline:2px solid #f2cb88;outline-offset:4px}small{color:#bfc5d0;display:block;margin-top:14px}</style></head><body><main class="card"><div class="brand">ARENA / COMMUNICATION</div><div class="check" aria-hidden="true">&#10003;</div><h1>Discord account linked</h1><p>Your account is linked. Private channel access is confirmed separately by the room dashboard.</p><p class="next"><strong>Return to your original ARENA tab.</strong><br>Close this tab and check the Discord panel. Your auction does not need to pause.</p><small>Lost your original tab? <a href="/">Open ARENA home</a>.</small></main></body></html>`
