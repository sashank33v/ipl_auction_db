"use strict";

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

function metrics(items) {
    const grid = node("div", null, "metrics");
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
    p.append(node("h2",title));
    if (description) p.append(node("p",description));
    return p;
}

function table(title, columns, rows, description) {
    const p = panel(title,description);
    if (!rows.length) {
        p.append(node("p","No recorded data for this period."));
        return p;
    }

    const wrap = node("div",null,"table-wrap");
    const t = node("table");
    const head = node("thead");
    const tr = node("tr");

    columns.forEach(c => tr.append(node("th",c)));
    head.append(tr);
    t.append(head);

    const body = node("tbody");
    rows.forEach(row => {
        const r = node("tr");
        row.forEach(value => r.append(node("td",value)));
        body.append(r);
    });

    t.append(body);
    wrap.append(t);
    p.append(wrap);
    return p;
}

function trend(title, rows, key) {
    const p = panel(title,"Observed daily counts in the selected IST date range.");

    if (!rows.length) {
        p.append(node("p","No observations."));
        return p;
    }

    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns,"svg");
    svg.setAttribute("viewBox","0 0 640 200");
    svg.setAttribute("role","img");
    svg.setAttribute("aria-label",title);

    const values = rows.map(r => Number(r[key] || 0));
    const max = Math.max(1,...values);

    function add(tag,attrs,text) {
        const e = document.createElementNS(ns,tag);
        Object.entries(attrs).forEach(([k,v]) => e.setAttribute(k,v));
        if (text !== undefined) e.textContent = text;
        svg.append(e);
    }

    for (let i=0;i<=4;i++) {
        const y=20+i*35;
        add("line",{
            x1:45,x2:620,y1:y,y2:y,
            stroke:"#263449","stroke-dasharray":"4 4"
        });
        add("text",{
            x:40,y:y+4,fill:"#a1aec1",
            "font-size":11,"text-anchor":"end"
        },Math.round(max*(4-i)/4));
    }

    const points=values.map((v,i) => [
        values.length===1?332:45+i*575/(values.length-1),
        160-v/max*140
    ]);

    add("polyline",{
        points:points.map(v=>v.join(",")).join(" "),
        fill:"none",stroke:"#e8bd72","stroke-width":3,
        "stroke-linejoin":"round"
    });

    points.forEach(([x,y],i) => {
        const circle=document.createElementNS(ns,"circle");
        circle.setAttribute("cx",x);
        circle.setAttribute("cy",y);
        circle.setAttribute("r",values.length>30?2:3);
        circle.setAttribute("fill","#e8bd72");

        const title=document.createElementNS(ns,"title");
        title.textContent=rows[i].date+": "+values[i];
        circle.append(title);
        svg.append(circle);
    });

    add("text",{x:45,y:187,fill:"#a1aec1","font-size":11},
        rows[0].date);
    add("text",{
        x:620,y:187,fill:"#a1aec1",
        "font-size":11,"text-anchor":"end"
    },rows[rows.length-1].date);

    p.append(svg);
    return p;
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
            ["Currently online · estimate",number(v.online_estimate)],
            ["Active users · period",number(d.observed_active_users)],
            ["Live auction sockets · users",number(v.socket_users)],
            ["Rooms created · period",number(d.rooms_created)],
            ["Active auctions · now",number(v.active_auctions)],
            ["Participants in started auctions",number(d.played_users)],
            ["Completed auctions · period",number(d.auctions_completed)],
            ["Accepted bids · period",number(d.accepted_bids)],
            ["Player purchases · period",number(d.players_sold)],
            ["Purchase value · period",money(d.total_purchase_value_cr)],
            ["Sampled peak online · period",number(d.sampled_peak_online)]
        ]));
        append(trend("User activity trend",d.daily||[],"active_users"));
        append(dailyTable(d));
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
        append(trend("Registrations",d.daily||[],"new_users"));
        append(trend("Active users",d.daily||[],"active_users"));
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
        append(trend("New rooms",d.daily||[],"rooms_created"));
        append(trend("Completed auctions",d.daily||[],"completed_auctions"));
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

loadHistory();
loadLive();
