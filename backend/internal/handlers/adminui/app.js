"use strict";

// Appearance is browser-local only. Keep all analytics state and requests untouched.
(() => {
    const key = "arena.admin.analytics.theme";
    const controls = document.querySelectorAll("[data-theme-choice]");
    function setTheme(value, persist = false) {
        const theme = value === "light" ? "light" : "dark";
        document.documentElement.dataset.theme = theme;
        controls.forEach(button => {
            button.setAttribute("aria-pressed", String(button.dataset.themeChoice === theme));
        });
        if (persist) {
            try { localStorage.setItem(key, theme); } catch (_) { /* Storage may be disabled. */ }
        }
    }
    let saved = null;
    try { saved = localStorage.getItem(key); } catch (_) { /* Default to dark. */ }
    setTheme(saved);
    controls.forEach(button => button.addEventListener("click", () => setTheme(button.dataset.themeChoice, true)));
    window.addEventListener("storage", event => {
        if (event.key === key) setTheme(event.newValue);
    });
})();

const $ = id => document.getElementById(id);
const fmt = new Intl.NumberFormat("en-IN");
const decimal = new Intl.NumberFormat("en-IN", {
    maximumFractionDigits: 2
});

let overview = null;
let live = null;
let selected = "overview";
let historyBusy = false;
let liveBusy = false;
let denied = false;
let controller = null;
let requestGeneration = 0;

const titles = {
    overview: "Overview",
    users: "User analytics",
    rooms: "Rooms & auctions",
    bids: "Bidding & players",
    teams: "Franchises",
    retention: "Engagement & retention",
    discord: "Discord integration",
    health: "System health"
};

function node(tag, text, cls) {
    const e = document.createElement(tag);
    if (text !== undefined && text !== null) {
        e.textContent = String(text);
    }
    if (cls) e.className = cls;
    return e;
}

function number(value) {
    return value === null || value === undefined
        ? "—" : fmt.format(value);
}

function money(value) {
    return value === null || value === undefined
        ? "—" : "₹" + decimal.format(Number(value)) + " Cr";
}

function ratio(n, d) {
    return d > 0 ? decimal.format(100*n/d) + "%" : "—";
}

function duration(seconds) {
    if (seconds === null || seconds === undefined) return "—";
    return decimal.format(Number(seconds)/60) + " min";
}

function timestamp(value) {
    if (!value) return "—";
    return new Date(value).toLocaleString("en-IN", {
        timeZone: "Asia/Kolkata"
    }) + " IST";
}

function metrics(items, variant = "") {
    const grid = node("div", null, "metrics" + (variant ? " " + variant : ""));
    items.forEach(([label,value]) => {
        const card = node("article",null,"metric");
        card.append(node("div",label,"metric-label"));
        card.append(node("div",value,"metric-value"));
        grid.append(card);
    });
    return grid;
}

function panel(title, description) {
    const p = node("article",null,"panel");
    const header = node("div",null,"panel-header");
    header.append(node("h2",title));
    if (description) header.append(node("p",description));
    p.append(header);
    return p;
}

function table(title, columns, rows, description) {
    const barColumn = title === "Registration cohort funnel" ? 2 : title === "Franchise performance" ? 5 : -1;
    const barValue = value => {
        if (value === null || value === undefined || String(value).trim() === "—") return null;
        const n = Number(String(value).replace(/[₹,%]/g, "").replace(/ Cr$/, ""));
        return Number.isFinite(n) && n >= 0 ? n : null;
    };
    const barMax = barColumn === 2 ? 100 : Math.max(1, ...rows.map(row => barValue(row[barColumn]) || 0));
    const p = panel(title,description);
    if (!rows.length) {
        p.append(node("p","No recorded data for this period.","empty-copy"));
        return p;
    }

    const wrap = node("div",null,"table-wrap");
    const t = node("table");
    const head = node("thead");
    const tr = node("tr");

    columns.forEach((c, index) => {
        const th = node("th",c);
        th.scope = "col";
        if (rows.length && index > 0 && rows.every(r => /^[₹\d—]/.test(String(r[index])))) th.classList.add("numeric");
        tr.append(th);
    });
    head.append(tr);
    t.append(head);

    const body = node("tbody");
    rows.forEach(row => {
        const r = node("tr");
        row.forEach((value,index) => {
            const cell = node("td",value);
            if (index > 0 && /^[₹\d—]/.test(String(value))) cell.className = "numeric";
            if (index === barColumn && barValue(value) !== null) {
                const ns = "http://www.w3.org/2000/svg";
                const bar = document.createElementNS(ns,"svg");
                bar.setAttribute("viewBox","0 0 100 6");
                bar.setAttribute("class","cell-bar");
                bar.setAttribute("aria-hidden","true");
                for (const [width, cls] of [[100,"bar-track"],[Math.min(100,100*barValue(value)/barMax),"bar-fill"]]) {
                    const rect = document.createElementNS(ns,"rect");
                    rect.setAttribute("width",width); rect.setAttribute("height",6); rect.setAttribute("rx",3); rect.setAttribute("class",cls); bar.append(rect);
                }
                cell.prepend(bar);
                cell.classList.add("bar-cell");
            }
            r.append(cell);
        });
        body.append(r);
    });

    t.append(body);
    wrap.append(t);
    p.append(wrap);
    return p;
}

function trend(title, rows, key) {
    const p = panel(title,"Observed daily counts in the selected IST date range.");
    p.classList.add("chart-panel");
    const isBar = key === "new_users" || key === "rooms_created";
    if (isBar) p.classList.add("bar-chart");
    if (key === "accepted_bids") p.classList.add("bid-chart");
    if (!rows.length) {
        p.append(node("p","No observations.","empty-copy"));
        return p;
    }
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns,"svg");
    svg.setAttribute("viewBox","0 0 640 256");
    svg.setAttribute("role","img");
    svg.setAttribute("aria-label",title + ". Use left and right arrow keys to inspect daily values.");
    svg.setAttribute("tabindex","0");
    const values = rows.map(r => Number(r[key] || 0));
    const target = Math.max(1,...values)/4;
    const magnitude = 10**Math.floor(Math.log10(Math.max(1,target)));
    const tick = [1,2,2.5,5,7.5,10].find(n=>n*magnitude>=target) || 10;
    const step = Math.max(1,Math.ceil(tick*magnitude));
    const ceiling = step*4;
    const left=58, right=616, top=20, bottom=218;
    function add(tag,attrs,text) {
        const e = document.createElementNS(ns,tag);
        Object.entries(attrs).forEach(([k,v]) => e.setAttribute(k,v));
        if (text !== undefined) e.textContent = text;
        svg.append(e);
        return e;
    }
    for (let i=0;i<=4;i++) {
        const y=top+i*(bottom-top)/4;
        add("line",{x1:left,x2:right,y1:y,y2:y,class:"chart-grid"});
        add("text",{x:left-12,y:y+4,"text-anchor":"end",class:"chart-axis"},number(ceiling-i*step));
    }
    const points=values.map((v,i)=>[
        values.length===1?(left+right)/2:isBar?left+(i+.5)*(right-left)/values.length:left+i*(right-left)/(values.length-1),
        bottom-v/ceiling*(bottom-top)
    ]);
    if (isBar) {
        const width = Math.min(38, (right-left)/values.length*.65);
        points.forEach(([x,y])=>add("rect",{x:x-width/2,y,width,height:Math.max(0,bottom-y),rx:Math.min(3,width/2),class:"chart-bar"}));
    } else if(points.length>1) {
        const line=points.map(v=>v.join(",")).join(" ");
        add("polygon",{points:`${points[0][0]},${bottom} ${line} ${points.at(-1)[0]},${bottom}`,class:"chart-area"});
        add("polyline",{points:line,class:"chart-line",fill:"none","stroke-linejoin":"round","stroke-linecap":"round"});
    }
    const labelIndices=new Set(Array.from({length:Math.min(7,rows.length)},(_,i)=>Math.round(i*(rows.length-1)/Math.max(1,Math.min(7,rows.length)-1))));
    points.forEach(([x,y],i)=>{
        const circle=add("circle",{cx:x,cy:y,r:isBar?0:values.length>30?2:3.5,class:"chart-point"});
        const label=document.createElementNS(ns,"title");
        label.textContent=rows[i].date+": "+values[i];
        circle.append(label);
        if(labelIndices.has(i)) {
            const date=rows[i].date;
            const short=date.slice(8,10)+"/"+date.slice(5,7);
            add("text",{x,y:242,"text-anchor":i===0&&rows.length>1?"start":i===rows.length-1&&rows.length>1?"end":"middle",class:"chart-axis"},short);
        }
    });
    // Read-only chart inspection, based on the same existing daily values.
    const guide=add("line",{class:"chart-guide",y1:top,y2:bottom,visibility:"hidden"});
    const marker=add("circle",{r:5,class:"chart-marker",visibility:"hidden"});
    const tip=add("g",{class:"chart-tooltip",visibility:"hidden","aria-hidden":"true"});
    function tipPart(tag, attrs) {
        const el=document.createElementNS(ns,tag); Object.entries(attrs).forEach(([k,v])=>el.setAttribute(k,v)); tip.append(el); return el;
    }
    tipPart("rect",{width:132,height:48,rx:6,class:"tooltip-bg"});
    const tipDate=tipPart("text",{x:11,y:17,class:"tooltip-date"});
    const tipValue=tipPart("text",{x:11,y:36,class:"tooltip-value"});
    let cursor=-1;
    const readout=node("span",null,"sr-only");
    readout.setAttribute("role","status");
    function inspect(i, announce=false) {
        cursor=Math.max(0,Math.min(points.length-1,i));
        const [x,y]=points[cursor];
        guide.setAttribute("x1",x); guide.setAttribute("x2",x);
        marker.setAttribute("cx",x); marker.setAttribute("cy",y);
        tip.setAttribute("transform",`translate(${Math.min(498,Math.max(left,x-66))} ${y<top+55?y+12:y-58})`);
        tipDate.textContent=rows[cursor].date; tipValue.textContent=number(values[cursor]);
        [guide,marker,tip].forEach(e=>e.setAttribute("visibility","visible"));
        if (announce) readout.textContent=rows[cursor].date+": "+number(values[cursor]);
    }
    function clear(){ [guide,marker,tip].forEach(e=>e.setAttribute("visibility","hidden")); }
    svg.addEventListener("pointermove",event=>{
        const matrix=svg.getScreenCTM(); if (!matrix) return;
        const point=svg.createSVGPoint(); point.x=event.clientX; point.y=event.clientY;
        const x=point.matrixTransform(matrix.inverse()).x;
        const index=points.reduce((best,p,i)=>Math.abs(p[0]-x)<Math.abs(points[best][0]-x)?i:best,0);
        inspect(index);
    });
    svg.addEventListener("pointerleave",()=>{if(document.activeElement!==svg) clear();});
    svg.addEventListener("focus",()=>inspect(cursor<0?0:cursor,true));
    svg.addEventListener("blur",clear);
    svg.addEventListener("keydown",event=>{
        if (!["ArrowLeft","ArrowRight","Home","End","Escape"].includes(event.key)) return;
        if(event.key==="Escape"){clear();return;}
        event.preventDefault(); inspect(event.key==="Home"?0:event.key==="End"?points.length-1:cursor+(event.key==="ArrowLeft"?-1:1),true);
    });
    const wrap=node("div",null,"chart-wrap");
    wrap.append(svg);
    p.append(wrap,readout);
    const legend=node("div",null,"chart-caption");
    const dot=node("span",null,"chart-key"); dot.setAttribute("aria-hidden","true");
    legend.append(dot,node("span",title),node("span","Daily count · IST","chart-unit"));
    p.append(legend);
    return p;
}

function splitPanels(...panels) {
    const group=node("div",null,"panel-pair");
    group.append(...panels);
    return group;
}

function dailyTable(d) {
    return table(
        "Daily activity",
        ["Date","Active","New users","Rooms","Joined","Played",
         "Bids","Sold","Completed","Peak online"],
        (d.daily || []).map(r => [
            r.date,number(r.active_users),number(r.new_users),
            number(r.rooms_created),number(r.joined_users),
            number(r.played_users),number(r.accepted_bids),
            number(r.players_sold),number(r.completed_auctions),
            number(r.peak_online)
        ]),
        "Daily distinct counts are not additive across days. Missing historical tracking can undercount activity."
    );
}

function render() {
    $("page-title").textContent=titles[selected];
    const descriptions = {overview:"Monitor product activity and auction operations.",users:"Track registrations, participation and observed activity.",rooms:"Understand room activity and auction lifecycle.",bids:"Review bidding behavior and player purchases.",teams:"Compare franchise activity and auction spending.",retention:"Understand the registration journey and repeat activity.",discord:"Review linked accounts and companion integration activity.",health:"Monitor recorded presence and analytics infrastructure."};
    document.querySelector(".page-description").textContent=descriptions[selected];
    const root=$("content");
    root.replaceChildren();

    if (denied) {
        root.append(panel(
            "Administrator access required",
            "Sign in with an authorized administrator account."
        ));
        return;
    }

    if (!overview && !live) {
        root.append(panel("Analytics unavailable",
            "Waiting for the first successful response. Try Refresh."));
        return;
    }

    const d=overview?.data || {};
    const v=live || {};
    const append=(...items)=>root.append(...items);

    if (selected==="overview") {
        append(metrics([
            ["Registered users · all time",number(d.registered_total)],
            ["Active users · period",number(d.observed_active_users)],
            ["Currently online · estimate",number(v.online_estimate)],
            ["Active auctions · now",number(v.active_auctions)]
        ],"primary-metrics"));
        const summary=panel("Auction activity","Selected period and current presence.");
        summary.classList.add("summary-panel");
        summary.append(metrics([
            ["Rooms created · period",number(d.rooms_created)],
            ["Completed auctions · period",number(d.auctions_completed)],
            ["Participants in started auctions",number(d.played_users)],
            ["Live auction sockets · users",number(v.socket_users)],
            ["Accepted bids · period",number(d.accepted_bids)],
            ["Player purchases · period",number(d.players_sold)],
            ["Purchase value · period",money(d.total_purchase_value_cr)],
            ["Sampled peak online · period",number(d.sampled_peak_online)]
        ],"compact-metrics"));
        const row=node("div",null,"overview-pair");
        row.append(trend("User activity trend",d.daily||[],"active_users"),summary);
        append(row,dailyTable(d));
    }

    if (selected==="users") {
        append(metrics([
            ["Registered users",number(d.registered_total)],
            ["New registrations",number(d.new_users)],
            ["Observed active users",number(d.observed_active_users)],
            ["Previously registered active users",number(d.returning_active_users)],
            ["Repeat active users",number(d.repeat_active_users)],
            ["Distinct users joining rooms",number(d.joined_users)],
            ["Participants in started auctions",number(d.played_users)],
            ["Distinct users placing accepted bids",number(d.bidder_users)]
        ]));
        append(splitPanels(trend("Registrations",d.daily||[],"new_users"),
            trend("Active users",d.daily||[],"active_users")));
        append(dailyTable(d));
    }

    if (selected==="rooms") {
        append(metrics([
            ["Existing rooms · all time",number(d.rooms_total)],
            ["Rooms created · period",number(d.rooms_created)],
            ["Waiting rooms · now",number(v.waiting_rooms)],
            ["In-progress rooms · now",number(v.in_progress_rooms)],
            ["Completed rooms · all time",number(v.completed_rooms)],
            ["Cancelled rooms · existing",number(v.cancelled_rooms)],
            ["Waiting rooms older than 24h",number(v.stale_waiting_rooms)],
            ["Active auctions · now",number(v.active_auctions)],
            ["Waiting auctions · now",number(v.waiting_auctions)],
            ["Paused auctions · now",number(v.paused_auctions)],
            ["Recovering auctions · now",number(v.recovering_auctions)],
            ["Auctions started · period",number(d.auctions_started)],
            ["Auctions completed · period",number(d.auctions_completed)],
            ["Started cohort completed",ratio(
                d.started_cohort_completed,d.auctions_started
            )],
            ["Average completed duration",duration(d.average_duration_seconds)],
            ["Mini-auctions completed",number(d.mini_auctions_completed)]
        ]));
        append(splitPanels(trend("New rooms",d.daily||[],"rooms_created"),
            trend("Completed auctions",d.daily||[],"completed_auctions")));
    }

    if (selected==="bids") {
        append(metrics([
            ["Accepted bids",number(d.accepted_bids)],
            ["Distinct bidders",number(d.bidder_users)],
            ["Players purchased",number(d.players_sold)],
            ["Unsold settlement events",number(d.unsold_settlements)],
            ["Total purchase value",money(d.total_purchase_value_cr)],
            ["Average purchase price",money(d.average_purchase_price_cr)],
            ["Smart Skip votes",number(d.skip_votes)],
            ["Skip cancellations",number(d.skip_cancellations)]
        ]));
        append(trend("Accepted bids",d.daily||[],"accepted_bids"));
        append(table(
            "Highest-value purchases",
            ["Player","Country","Role","Franchise","Price"],
            (d.top_purchases||[]).map(x=>[
                x.player,x.country,x.role,x.franchise,money(x.price_cr)
            ])
        ));
    }

    if (selected==="teams") {
        append(table(
            "Franchise performance",
            ["Code","Franchise","Selections","Accepted bids",
             "Purchases","Spent"],
            (d.franchises||[]).map(x=>[
                x.code,x.name,number(x.selections),number(x.bids),
                number(x.purchases),money(x.spent_cr)
            ]),
            "Selections, bids and purchases use their respective event dates."
        ));
    }

    if (selected==="retention") {
        const c=d.cohort||{};
        append(metrics([
            ["Registered cohort",number(c.registered)],
            ["Joined rooms",number(c.joined)],
            ["Participated in started auctions",number(c.played)],
            ["Placed accepted bids",number(c.bid)],
            ["Registration → join",ratio(c.joined,c.registered)],
            ["Registration → bidder",ratio(c.bid,c.registered)],
            ["Repeat active users",number(d.repeat_active_users)],
            ["Observed next-day return",ratio(d.d1_returned,d.d1_eligible)],
            ["Eligible D1 registrations",number(d.d1_eligible)],
            ["Observed D1 returns",number(d.d1_returned)]
        ]));

        append(table(
            "Registration cohort funnel",
            ["Stage","Users","Share of registrations"],
            [
                ["Registered",number(c.registered),ratio(c.registered,c.registered)],
                ["Joined room",number(c.joined),ratio(c.joined,c.registered)],
                ["Member of started auction",number(c.played),ratio(c.played,c.registered)],
                ["Placed accepted bid",number(c.bid),ratio(c.bid,c.registered)]
            ],
            "Each stage is a subset of the preceding stage, within this period."
        ));

        append(panel(
            "Tracking coverage",
            "Activity includes recorded heartbeats, logins, room joins, "+
            "accepted bids, nominations and skip actions. D1 excludes "+
            "incomplete days and pre-tracking registration cohorts. "+
            "Tracking migration installed: "+timestamp(d.tracking_since)
        ));
    }

    if (selected==="discord") {
        const x=v.discord;
        if (!x) append(panel("Discord analytics unavailable", "The companion schema or read-only analytics grants are not installed, or its metrics query failed. This does not affect Arena."));
        else append(metrics([
            ["Active linked accounts",number(x.active_links)],
            ["Ready room integrations",number(x.ready_slots)],
            ["Provisioning slots",number(x.provisioning_slots)],
            ["Cleaning slots",number(x.cleaning_slots)],
            ["Archived slots",number(x.archived_slots)],
            ["Archived generations",number(x.archived_generations)],
            ["Pending commentary events",number(x.pending_commentary)]
        ]));
        append(panel("Integration monitoring", "These are database aggregates, not gateway health or chat/voice presence. Use companion metrics for operational health."));
    }
    if (selected==="health") {
        append(metrics([
            ["Estimated online users",number(v.online_estimate)],
            ["Recently used sessions · distinct users",number(v.recent_http_users)],
            ["Connected socket users",number(v.socket_users)],
            ["Live socket connections",number(v.socket_connections)],
            ["Rooms with connected sockets",number(v.socket_rooms)],
            ["Analytics pool capacity",number(v.pool_max)],
            ["Analytics acquired connections",number(v.pool_acquired)],
            ["Analytics idle connections",number(v.pool_idle)],
            ["Pending outbox events",number(v.outbox_pending)],
            ["Failed outbox events",number(v.outbox_failed)],
            ["Sampled peak online",number(d.sampled_peak_online)],
            ["Sampled peak socket users",number(d.sampled_peak_socket_users)],
            ["Sampled peak connections",number(d.sampled_peak_connections)],
            ["Sampled peak active auctions",number(d.sampled_peak_active_auctions)],
            ["Presence samples collected",number(d.presence_sample_count)]
        ]));

        append(panel(
            "Technical monitoring",
            "Use the existing 6H Prometheus/Grafana/Loki dashboards for "+
            "request latency, CPU, memory, timer execution, logs and "+
            "detailed database contention."
        ));
    }
}

async function getJSON(path,signal) {
    const response=await fetch(path,{
        credentials:"same-origin",
        cache:"no-store",
        signal
    });

    if (response.status===401 || response.status===403) {
        denied=true;
        overview=null;
        live=null;
        $("export").disabled=true;
        render();
        throw new Error("Administrator authentication required");
    }

    if (!response.ok) {
        throw new Error("Request unavailable ("+response.status+")");
    }

    return response.json();
}

function query() {
    if ($("period").value==="custom") {
        return new URLSearchParams({
            from:$("from").value,
            to:$("to").value
        }).toString();
    }
    return "days="+$("period").value;
}

async function loadHistory(force=false) {
    if (denied || (historyBusy&&!force)) return;
    if (controller) controller.abort();

    controller=new AbortController();
    const generation=++requestGeneration;
    historyBusy=true;

    try {
        const data=await getJSON(
            "/admin/analytics/overview?"+query(),controller.signal
        );

        if (generation!==requestGeneration||denied) return;
        overview=data;

        $("from").value=data.from;
        $("to").value=data.to;
        $("export").disabled=false;
        $("history-status").textContent=
            data.from+" to "+data.to+" · Updated "+timestamp(data.data.as_of);
        render();
    } catch (err) {
        if (err.name==="AbortError" || generation!==requestGeneration || denied) return;
        $("history-status").textContent=
            err.message+(overview?" · Previous data retained":"");
    } finally {
        if (generation===requestGeneration) historyBusy=false;
    }
}

async function loadLive() {
    if (denied||liveBusy) return;
    liveBusy=true;

    try {
        const data=await getJSON("/admin/analytics/live");
        if (denied) return;

        live=data;
        $("live-status").textContent=
            "Live sample: "+timestamp(data.as_of);

        if (["overview","rooms","health","discord"].includes(selected)) render();
    } catch (err) {
        $("live-status").textContent=
            err.message+(live?" · Stale live sample":"");
    } finally {
        liveBusy=false;
    }
}

document.querySelectorAll("[data-tab]").forEach(button=>{
    button.addEventListener("click",()=>{
        selected=button.dataset.tab;
        document.querySelectorAll("[data-tab]").forEach(b=>{
            b.setAttribute("aria-pressed",String(b===button));
        });
        render();
    });
});

$("filters").addEventListener("submit",event=>{
    event.preventDefault();
    loadHistory(true);
});

$("period").addEventListener("change",()=>{
    if ($("period").value!=="custom") loadHistory(true);
});

["from","to"].forEach(id=>{
    $(id).addEventListener("change",()=>{
        $("period").value="custom";
    });
});

$("refresh").addEventListener("click",()=>{
    denied=false;
    loadHistory(true);
    loadLive();
});

$("export").addEventListener("click",()=>{
    if (!overview||denied) return;

    const columns=[
        "date","active_users","new_users","rooms_created",
        "joined_users","played_users","accepted_bids",
        "players_sold","completed_auctions","peak_online"
    ];

    // Only fixed column names, dates and numeric values are exported.
    const csv=[
        columns.join(","),
        ...(overview.data.daily||[]).map(r=>
            columns.map(k=>r[k]??"").join(",")
        )
    ].join("\n");

    const url=URL.createObjectURL(
        new Blob([csv],{type:"text/csv;charset=utf-8"})
    );
    const a=node("a");
    a.href=url;
    a.download="arena-analytics-"+overview.from+"-"+overview.to+".csv";
    a.click();
    setTimeout(()=>URL.revokeObjectURL(url),1000);
});

setInterval(()=>{
    if (!document.hidden) loadLive();
},15000);

setInterval(()=>{
    if (!document.hidden) loadHistory();
},60000);

document.addEventListener("visibilitychange",()=>{
    if (!document.hidden) {
        loadLive();
        loadHistory();
    }
});

// Status colors reflect the existing status messages, not inferred gateway health.
const statusObserver = new MutationObserver(() => {
    for (const id of ["history-status","live-status"]) {
        const el=$(id), text=el.textContent;
        el.parentElement.dataset.state = /retained|stale|unavailable|required/i.test(text) ? "attention" : /Updated |^Live sample:/.test(text) ? "available" : "waiting";
    }
});
for (const id of ["history-status","live-status"]) statusObserver.observe($(id),{childList:true,characterData:true,subtree:true});

loadHistory();
loadLive();
