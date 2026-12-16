"use strict";
(function () {
  var BT = "\x60";
  var state = { q: "", agents: [], project: "", tag: "", status: "", starred: false, day: "", sel: null, mask: false, tools: true, offset: 0 };
  var cache = { stats: null, facets: null, rows: [], total: 0, detail: null };
  var $ = function (id) { return document.getElementById(id); };

  function el(tag, attrs) {
    var n = document.createElement(tag);
    if (attrs) for (var k in attrs) {
      var v = attrs[k];
      if (v == null || v === false) continue;
      if (k === "class") n.className = v;
      else if (k === "text") n.textContent = v;
      else if (k.slice(0, 2) === "on") n.addEventListener(k.slice(2), v);
      else n.setAttribute(k, v === true ? "" : v);
    }
    for (var i = 2; i < arguments.length; i++) add(n, arguments[i]);
    return n;
  }
  function add(n, c) {
    if (c == null || c === false) return;
    if (Array.isArray(c)) { c.forEach(function (x) { add(n, x); }); return; }
    n.appendChild(typeof c === "string" || typeof c === "number" ? document.createTextNode(String(c)) : c);
  }
  function svg(path) {
    var s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    s.setAttribute("viewBox", "0 0 24 24"); s.innerHTML = path; return s;
  }
  var ICON = {
    restore: '<path d="M4 12a8 8 0 1 0 2.3-5.6"/><path d="M4 4v5h5"/>',
    copy: '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V6a2 2 0 0 1 2-2h9"/>',
    down: '<path d="M12 4v11m0 0-4-4m4 4 4-4M5 20h14"/>',
    star: '<path d="m12 3 2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.9 1-6.1L3.2 9.5l6.1-.9z"/>',
    play: '<path d="m7 4 13 8-13 8z"/>',
    shield: '<path d="M12 3 4 6v6c0 5 3.5 8 8 9 4.5-1 8-4 8-9V6z"/><path d="m9 12 2 2 4-4"/>',
    tool: '<path d="M14.7 6.3a4 4 0 0 0-5.4 5.4L3 18v3h3l6.3-6.3a4 4 0 0 0 5.4-5.4l-2.5 2.5-2.4-.6-.6-2.4z"/>'
  };

  function api(path, opts) {
    opts = opts || {};
    opts.headers = Object.assign({ "X-Agentattic": "1" }, opts.headers || {});
    return fetch(path, opts).then(function (r) {
      if (!r.ok) return r.json().catch(function () { return {}; }).then(function (j) { throw new Error(j.error || r.statusText); });
      return r.json();
    });
  }
  function toast(msg) {
    var t = $("toast"); t.textContent = msg; t.classList.add("show");
    clearTimeout(toast.t); toast.t = setTimeout(function () { t.classList.remove("show"); }, 1800);
  }
  function fmtN(n) { return n >= 10000 ? (n / 1000).toFixed(n >= 100000 ? 0 : 1) + "k" : n.toLocaleString("en-US"); }
  function ago(iso) {
    if (!iso) return "";
    var s = (Date.now() - new Date(iso).getTime()) / 1000;
    if (s < 60) return "just now";
    if (s < 3600) return Math.floor(s / 60) + "m ago";
    if (s < 86400) return Math.floor(s / 3600) + "h ago";
    if (s < 86400 * 30) return Math.floor(s / 86400) + "d ago";
    return new Date(iso).toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });
  }
  function fmtTime(iso) {
    if (!iso) return "";
    return new Date(iso).toLocaleString("en-US", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
  }
  function short(p) {
    if (!p) return "";
    return p.replace(/\/(home|Users)\/[^\/\s']+/g, "~").replace(/[A-Za-z]:\\Users\\[^\\\s']+/g, "~");
  }
  function base(p) { var s = short(p).replace(/[\/\\]+$/, ""); var i = Math.max(s.lastIndexOf("/"), s.lastIndexOf("\\")); return i >= 0 ? s.slice(i + 1) : s; }
  function plural(n, w) { return n + " " + w + (n === 1 ? "" : "s"); }
  function agentName(a) { return (cache.stats && cache.stats.agents[a]) || a; }

  function snippet(s) {
    var f = document.createDocumentFragment();
    s.split("\x02").forEach(function (part, i) {
      if (i === 0) { add(f, part); return; }
      var j = part.indexOf("\x03");
      if (j < 0) { add(f, part); return; }
      f.appendChild(el("mark", { text: part.slice(0, j) }));
      add(f, part.slice(j + 1));
    });
    return f;
  }
  function terms() {
    return state.q.replace(/"/g, " ").split(/\s+/).filter(function (t) { return t.length > 1; });
  }
  function hl(text, node) {
    var ts = terms();
    if (!ts.length) { add(node, text); return node; }
    var re = new RegExp("(" + ts.map(function (t) { return t.replace(/[.*+?^$\x7b}()|[\]\\]/g, "\\$&"); }).join("|") + ")", "gi");
    var last = 0, m;
    while ((m = re.exec(text))) {
      add(node, text.slice(last, m.index));
      node.appendChild(el("mark", { text: m[0] }));
      last = m.index + m[0].length;
      if (m[0].length === 0) re.lastIndex++;
    }
    add(node, text.slice(last));
    return node;
  }
  function md(text) {
    var root = el("div", { class: "body" });
    var fence = new RegExp(BT + BT + BT + "[^\\n]*\\n([\\s\\S]*?)" + BT + BT + BT, "g");
    var last = 0, m;
    while ((m = fence.exec(text))) {
      inline(text.slice(last, m.index), root);
      root.appendChild(hl(m[1].replace(/\n$/, ""), el("pre")));
      last = m.index + m[0].length;
    }
    inline(text.slice(last), root);
    return root;
  }
  function inline(t, root) {
    var parts = t.split(BT);
    parts.forEach(function (p, i) {
      if (i % 2 === 1 && i < parts.length - 1) root.appendChild(hl(p, el("code")));
      else hl(i % 2 === 1 ? BT + p : p, root);
    });
  }

  function query(extra) {
    var p = new URLSearchParams();
    if (state.q) p.set("q", state.q);
    if (state.agents.length) p.set("agent", state.agents.join(","));
    if (state.project) p.set("project", state.project);
    if (state.tag) p.set("tag", state.tag);
    if (state.status) p.set("status", state.status);
    if (state.starred) p.set("starred", "1");
    if (state.day) { p.set("from", state.day); p.set("to", state.day); }
    if (extra) for (var k in extra) p.set(k, extra[k]);
    return p.toString();
  }

  function loadStats() {
    return api("/api/stats").then(function (j) {
      cache.stats = j;
      var s = j.stats, c = $("chips");
      c.textContent = "";
      add(c, [
        el("span", { class: "chip safe", title: "Sessions copied into your attic: safe from agent cleanup" }, el("span", { class: "ok", text: "● " }), el("b", { text: fmtN(s.sessions) }), " backed up"),
        el("span", { class: "chip rescue", title: "Sessions whose original file the agent has deleted; only your attic still has them" }, el("b", { text: fmtN(s.rescued) }), " rescued"),
        j.last_sync ? el("span", { class: "chip", title: "Last backup pass" }, "last backup ", el("b", { text: ago(j.last_sync.at) })) : null
      ]);
      var info = j.info || {}, l = $("local");
      l.textContent = "";
      add(l, [
        el("div", null, el("span", { class: "ok", text: "● " }), "100% local · no network · no telemetry"),
        info.retention ? el("div", { text: info.retention }) : null,
        el("div", { text: "agentattic " + j.version + (j.last_sync ? " · backed up " + ago(j.last_sync.at) : "") })
      ]);
    });
  }

  function fbtn(on, label, n, onclick, dot) {
    return el("button", { class: "fi" + (on ? " on" : ""), onclick: onclick, title: label },
      dot ? el("span", { class: "dot " + dot }) : null, el("span", { class: "nm", text: label }), n != null ? el("span", { class: "n", text: fmtN(n) }) : null);
  }

  function loadFacets() {
    return api("/api/facets").then(function (f) { cache.facets = f; renderFacets(); });
  }
  function renderFacets() {
    var f = cache.facets; if (!f) return;
    var a = $("f-agents"); a.textContent = "";
    f.agents.forEach(function (x) {
      var on = state.agents.indexOf(x.name) >= 0;
      add(a, fbtn(on, agentName(x.name), x.count, function () {
        state.agents = on ? state.agents.filter(function (y) { return y !== x.name; }) : state.agents.concat([x.name]);
        refresh();
      }, x.name));
    });
    var st = $("f-status"); st.textContent = "";
    var rescued = cache.stats ? cache.stats.stats.rescued : null;
    add(st, [
      fbtn(!state.status && !state.starred, "All sessions", null, function () { state.status = ""; state.starred = false; refresh(); }),
      fbtn(state.status === "rescued", "Rescued from deletion", rescued, function () { state.status = state.status === "rescued" ? "" : "rescued"; refresh(); }),
      fbtn(state.starred, "Starred", null, function () { state.starred = !state.starred; refresh(); })
    ]);
    var t = $("f-tags"); t.textContent = "";
    if (!f.tags.length) add(t, el("span", { class: "fi", text: "No tags yet" }));
    f.tags.forEach(function (x) {
      add(t, el("span", { class: "tag" + (state.tag === x.name ? " on" : ""), onclick: function () { state.tag = state.tag === x.name ? "" : x.name; refresh(); } }, "#" + x.name + " ", el("small", { text: x.count })));
    });
    var p = $("f-projects"); p.textContent = "";
    f.projects.forEach(function (x) {
      add(p, fbtn(state.project === x.name, base(x.name) || x.name, x.count, function () { state.project = state.project === x.name ? "" : x.name; refresh(); }));
      p.lastChild.title = short(x.name);
    });
  }

  function loadTimeline() { return api("/api/timeline?" + query()).then(renderTimeline); }
  function renderTimeline(days) {
    var box = $("timeline"); box.textContent = "";
    var N = 90, map = {}, end = new Date();
    days.forEach(function (d) { map[d.day] = d; });
    if (days.length) { var last = new Date(days[days.length - 1].day + "T00:00:00Z"); if (last > end) end = last; }
    var list = [];
    for (var i = N - 1; i >= 0; i--) {
      var d = new Date(Date.UTC(end.getUTCFullYear(), end.getUTCMonth(), end.getUTCDate() - i));
      var k = d.toISOString().slice(0, 10);
      list.push(map[k] || { day: k, agents: {}, total: 0 });
    }
    var max = Math.max.apply(null, list.map(function (d) { return d.total; }).concat([1]));
    var total = list.reduce(function (s, d) { return s + d.total; }, 0);
    add(box, el("div", { class: "tl-head" }, el("span", { text: "Activity · last 90 days" }), el("span", { text: total + " sessions" + (state.day ? " · " + state.day : "") })));
    var W = 900, H = 64, bw = W / N;
    var ns = "http://www.w3.org/2000/svg";
    var s = document.createElementNS(ns, "svg");
    s.setAttribute("viewBox", "0 0 " + W + " " + H); s.setAttribute("preserveAspectRatio", "none");
    var colors = { claude: "#f0905a", codex: "#38bdf8", gemini: "#a78bfa", cursor: "#f472b6" };
    list.forEach(function (d, i) {
      var x = i * bw;
      if (state.day === d.day) { var hi = document.createElementNS(ns, "rect"); hi.setAttribute("class", "sel"); hi.setAttribute("x", x); hi.setAttribute("y", 0); hi.setAttribute("width", bw); hi.setAttribute("height", H); s.appendChild(hi); }
      var y = H;
      ["claude", "codex", "gemini", "cursor"].concat(Object.keys(d.agents).filter(function (a) { return !colors[a]; })).forEach(function (a) {
        var n = d.agents[a]; if (!n) return;
        var h = Math.max(2, (n / max) * (H - 4));
        y -= h;
        var r = document.createElementNS(ns, "rect");
        r.setAttribute("x", x + 1.5); r.setAttribute("y", y); r.setAttribute("width", Math.max(1, bw - 3)); r.setAttribute("height", h - 1);
        r.setAttribute("rx", 1.5); r.setAttribute("fill", colors[a] || "#94a3b8"); r.setAttribute("opacity", state.day && state.day !== d.day ? .35 : .9);
        s.appendChild(r);
      });
      var bg = document.createElementNS(ns, "rect");
      bg.setAttribute("class", "bg"); bg.setAttribute("x", x); bg.setAttribute("y", 0); bg.setAttribute("width", bw); bg.setAttribute("height", H);
      var tt = document.createElementNS(ns, "title"); tt.textContent = d.day + " · " + d.total + " sessions"; bg.appendChild(tt);
      bg.addEventListener("click", function () { state.day = state.day === d.day ? "" : d.day; refresh(); });
      s.appendChild(bg);
    });
    box.appendChild(s);
    var lab = function (d) { return new Date(d.day + "T00:00:00Z").toLocaleDateString("en-US", { month: "short", day: "numeric", timeZone: "UTC" }); };
    add(box, el("div", { class: "axis" }, el("span", { text: lab(list[0]) }), el("span", { text: lab(list[Math.floor(N / 2)]) }), el("span", { text: lab(list[N - 1]) })));
  }

  function loadList(append) {
    if (!append) state.offset = 0;
    return api("/api/sessions?" + query({ limit: 60, offset: state.offset })).then(function (j) {
      cache.rows = append ? cache.rows.concat(j.sessions) : j.sessions;
      cache.total = j.total;
      renderList();
      if (!append && cache.rows.length && !state.sel) {
        select(cache.rows[0].key, cache.rows[0].hit_seq, true);
      }
      if (!cache.rows.length) renderDetailEmpty();
    });
  }
  function filtersActive() { return !!(state.q || state.agents.length || state.project || state.tag || state.status || state.starred || state.day); }
  function renderList() {
    var l = $("list"); l.textContent = "";
    $("count").textContent = cache.total.toLocaleString("en-US") + (state.q ? " matching sessions" : " sessions");
    $("clear").hidden = !filtersActive();
    if (!cache.rows.length) {
      if (cache.stats && cache.stats.stats.sessions === 0) {
        add(l, el("div", { class: "empty" }, el("img", { src: "logo.svg", width: 48, height: 48, alt: "" }), el("h2", { text: "Your attic is empty" }),
          el("p", null, "agentattic watches ", el("code", { text: "~/.claude/projects" }), ", ", el("code", { text: "~/.codex/sessions" }), ", ", el("code", { text: "~/.gemini/tmp" }), " and Cursor's chat database. Run a coding agent once, then press Back up now.")));
      } else add(l, el("div", { class: "empty" }, el("h2", { text: "Nothing matches" }), el("p", { text: "Try fewer words, another agent, or clear the filters." })));
      return;
    }
    cache.rows.forEach(function (r) { l.appendChild(item(r)); });
    if (cache.rows.length < cache.total) {
      add(l, el("button", { class: "btn more", text: "Load more", onclick: function () { state.offset += 60; loadList(true); } }));
    }
  }
  function item(r) {
    return el("div", { class: "item" + (state.sel === r.key ? " sel" : ""), "data-key": r.key, role: "option", onclick: function () { select(r.key, r.hit_seq); } },
      el("div", { class: "r1" }, el("span", { class: "pill " + r.agent, text: r.agent }), el("span", { class: "proj", text: base(r.project), title: short(r.project) }),
        r.branch ? el("span", { text: "⎇ " + r.branch }) : null, el("span", { class: "when", text: ago(r.updated_at), title: r.updated_at })),
      el("div", { class: "t", text: r.title || "Untitled session" }),
      r.snippet ? el("div", { class: "snip" }, snippet(r.snippet)) : null,
      el("div", { class: "r3" },
        !r.source_present ? el("span", { class: "badge", title: "The agent deleted the original transcript. agentattic still has it.", text: "rescued" }) : null,
        r.starred ? el("span", { class: "star", text: "★" }) : null,
        el("span", { text: plural(r.user_messages, "prompt") + " · " + plural(r.tool_calls, "tool call") }),
        r.hits > 1 ? el("span", { text: "· " + r.hits + " hits" }) : null,
        r.tags.map(function (t) { return el("span", { class: "tag", text: "#" + t }); }))
    );
  }

  function select(key, hitSeq, quiet) {
    state.sel = key;
    Array.prototype.forEach.call(document.querySelectorAll(".item"), function (n) { n.classList.toggle("sel", n.getAttribute("data-key") === key); });
    if (!quiet) history.replaceState(null, "", "#" + encodeURIComponent(key));
    return loadDetail(key, hitSeq);
  }
  function loadDetail(key, hitSeq) {
    return api("/api/sessions/" + encodeURIComponent(key) + (state.mask ? "?mask=1" : "")).then(function (j) {
      cache.detail = j;
      renderDetail(j, hitSeq);
    }).catch(function (e) { toast(e.message); });
  }
  function renderDetailEmpty() {
    var d = $("detail"); d.textContent = "";
    add(d, el("div", { class: "dempty" }, el("img", { src: "logo.svg", width: 56, height: 56, alt: "" }), el("h2", { text: "Pick a session to replay it" }),
      el("div", { text: "Every Claude Code, Codex and Gemini CLI session, kept safe after the agent forgets it." })));
  }
  function copy(text, msg) {
    var done = function () { toast(msg || "Copied"); };
    if (navigator.clipboard && window.isSecureContext) navigator.clipboard.writeText(text).then(done, function () { fallbackCopy(text); done(); });
    else { fallbackCopy(text); done(); }
  }
  function fallbackCopy(text) {
    var t = el("textarea", { class: "offscreen" }); t.value = text; document.body.appendChild(t); t.select();
    try { document.execCommand("copy"); } catch (e) { /* ignore */ }
    t.remove();
  }
  function post(path, body, method) {
    return api(path, { method: method || "POST", headers: { "Content-Type": "application/json" }, body: body ? JSON.stringify(body) : undefined });
  }
  function renderDetail(j, hitSeq) {
    var s = j.session, d = $("detail");
    var keyPath = "/api/sessions/" + encodeURIComponent(s.key);
    d.textContent = "";
    var exportMenu = el("div", { class: "menu" });
    var pop = null;
    function dl(label, sub, fmt, red) {
      return el("button", { onclick: function () {
        var a = el("a", { href: keyPath + "/export?format=" + fmt + (red ? "&redact=1" : ""), download: "" });
        document.body.appendChild(a); a.click(); a.remove();
      } }, label, el("small", { text: sub }));
    }
    exportMenu.appendChild(el("button", { class: "btn", onclick: function (e) {
      e.stopPropagation();
      if (pop) { pop.remove(); pop = null; return; }
      pop = el("div", { class: "pop" },
        dl("Markdown", "Readable transcript", "md", false), dl("Markdown, secrets masked", "Safe to paste into an issue", "md", true),
        dl("JSON", "agentattic.session.v1", "json", false), dl("JSON, secrets masked", "For sharing or tooling", "json", true));
      exportMenu.appendChild(pop);
      document.addEventListener("click", function close() { if (pop) { pop.remove(); pop = null; } document.removeEventListener("click", close); });
    } }, svg(ICON.down), "Export"));
    var tagInput = el("input", { placeholder: "+ add tag", onkeydown: function (e) {
      if (e.key !== "Enter" || !tagInput.value.trim()) return;
      post(keyPath + "/tags", { tag: tagInput.value }).then(function () { return Promise.all([loadDetail(s.key), loadFacets(), loadList()]); }).catch(function (er) { toast(er.message); });
    } });
    var head = el("div", { class: "dhead" },
      el("h1", { text: s.title || "Untitled session" }),
      el("div", { class: "meta" },
        el("span", null, el("span", { class: "pill " + s.agent, text: s.agent === "cursor" && s.version ? s.version : agentName(s.agent) })),
        el("span", { class: "mono", title: short(s.project) }, el("b", { text: "project" }), short(s.project) || "—"),
        s.branch ? el("span", { class: "mono" }, el("b", { text: "branch" }), s.branch) : null,
        s.model ? el("span", { class: "mono" }, el("b", { text: "model" }), s.model) : null,
        el("span", null, el("b", { text: "started" }), fmtTime(s.started_at)),
        el("span", null, el("b", { text: "last" }), fmtTime(s.updated_at)),
        el("span", null, el("b", { text: "turns" }), plural(s.user_messages, "prompt") + " · " + plural(s.tool_calls, "tool call"))),
      el("div", { class: "actions" },
        j.resume ? el("div", { class: "resume" }, el("code", { text: short(j.resume) }),
          el("button", { class: "btn primary", onclick: function () { copy(j.resume, "Resume command copied"); } }, svg(ICON.copy), "Copy resume")) :
          el("span", { class: "noresume", text: "Reopen in " + agentName(s.agent) + " chat history", title: "This session has no terminal resume command" }),
        exportMenu,
        el("button", { class: "btn" + (s.starred ? " on" : ""), title: "Star", onclick: function () {
          post(keyPath + "/star", { starred: !s.starred }).then(function () { return Promise.all([loadDetail(s.key), loadList()]); });
        } }, svg(ICON.star), s.starred ? "Starred" : "Star"),
        el("span", { class: "sep" }),
        el("button", { class: "btn" + (state.tools ? "" : " on"), title: "Show or hide tool calls and results", onclick: function () { state.tools = !state.tools; renderDetail(j); } }, svg(ICON.tool), state.tools ? "Tools shown" : "Tools hidden"),
        el("button", { class: "btn" + (state.mask ? " on" : ""), title: "Mask API keys, tokens, passwords and e-mail addresses", onclick: function () { state.mask = !state.mask; loadDetail(s.key); } }, svg(ICON.shield), state.mask ? "Secrets masked" + (j.masked ? " (" + j.masked + ")" : "") : "Mask secrets"),
        el("button", { class: "btn", title: "Replay the session step by step", onclick: function () { replay(); } }, svg(ICON.play), "Replay")),
      el("div", { class: "tagsrow" }, s.tags.map(function (t) {
        return el("span", { class: "tag on" }, "#" + t, el("button", { class: "x", title: "Remove tag", text: "×", onclick: function () {
          post(keyPath + "/tags/" + encodeURIComponent(t), null, "DELETE").then(function () { return Promise.all([loadDetail(s.key), loadFacets(), loadList()]); });
        } }));
      }), tagInput)
    );
    d.appendChild(head);
    if (!s.source_present) {
      add(d, el("div", { class: "rescued" }, svg(ICON.shield), el("div", null, el("b", { text: "Rescued. " }),
        agentName(s.agent) + " deleted the original transcript" + (s.gone_at ? " on " + new Date(s.gone_at).toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" }) : "") + ". This copy now lives only in your attic. ", j.restorable ? el("span", null, "Restore it and ", agentName(s.agent), " can resume it again (or run ", el("code", { text: "agentattic restore " + s.id.slice(0, 8) }), ").") : "You can read and export it here; it cannot be written back into the app's database."),
        j.restorable ? el("button", { class: "btn primary restore", title: "Write the transcript back to the agent's folder. Never overwrites an existing file.", onclick: function () {
          post(keyPath + "/restore").then(function () {
            toast("Restored for " + agentName(s.agent) + " · resume it with Copy resume");
            return Promise.all([loadDetail(s.key), loadList(), loadStats(), loadFacets()]);
          }).catch(function (e) { toast(e.message); });
        } }, svg(ICON.restore), "Restore for " + agentName(s.agent)) : null));
    }
    var box = el("div", { class: "msgs", id: "msgs" });
    var hitNode = null;
    j.messages.forEach(function (m) {
      var n = msg(m);
      if (!n) return;
      if (hitSeq != null && hitSeq >= 0 && m.seq === hitSeq) { n.classList.add("hit"); hitNode = n; }
      box.appendChild(n);
    });
    d.appendChild(box);
    if (hitNode) setTimeout(function () { if (hitNode.tagName === "DETAILS") hitNode.open = true; hitNode.scrollIntoView({ block: "center" }); }, 30);
    else d.scrollTop = 0;
  }
  function preview(t) { return t.replace(/\s+/g, " ").slice(0, 140); }
  function msg(m) {
    var who = { user: "You", assistant: "Assistant", system: "System", tool: "Tool" }[m.role] || m.role;
    var time = m.time ? el("time", { text: fmtTime(m.time) }) : null;
    var det = function (cls, label) {
      var dt = el("details", { class: "tool " + cls }, el("summary", null, el("span", { class: "tn", text: label }), el("span", { class: "prev", text: preview(m.text) }), time));
      dt.appendChild(hl(m.text, el("pre")));
      return dt;
    };
    if (m.kind === "tool_call") return state.tools ? det("", "⚒ " + (m.tool || "tool")) : null;
    if (m.kind === "tool_result") return state.tools ? det("res", "↳ result") : null;
    if (m.kind === "thinking") return det("think", "thinking");
    if (m.role === "system") return det("sys", "system");
    return el("div", { class: "m " + m.role }, el("div", { class: "who" }, el("span", { text: who }), time), md(m.text));
  }
  function replay() {
    var box = $("msgs"); if (!box) return;
    var kids = Array.prototype.slice.call(box.children);
    kids.forEach(function (k) { k.classList.add("hidden"); });
    box.classList.add("replaying");
    $("detail").scrollTop = 0;
    var i = 0;
    clearInterval(replay.t);
    replay.t = setInterval(function () {
      if (i >= kids.length) { clearInterval(replay.t); box.classList.remove("replaying"); return; }
      kids[i].classList.remove("hidden");
      kids[i].scrollIntoView({ block: "end", behavior: "smooth" });
      i++;
    }, 420);
  }

  function refresh() {
    renderFacets();
    return Promise.all([loadTimeline(), loadList()]);
  }
  function syncNow() {
    var b = $("sync"); b.classList.add("spin"); b.disabled = true;
    post("/api/sync").then(function (r) {
      toast("Backed up · " + r.copied + " new copies" + (r.gone ? " · " + r.gone + " newly rescued" : "") + " · " + r.indexed + " indexed");
      return Promise.all([loadStats(), loadFacets(), refresh()]);
    }).catch(function (e) { toast(e.message); }).then(function () { b.classList.remove("spin"); b.disabled = false; });
  }

  var qt;
  $("q").addEventListener("input", function (e) {
    clearTimeout(qt);
    qt = setTimeout(function () { state.q = e.target.value.trim(); state.sel = null; refresh(); }, 160);
  });
  $("sync").addEventListener("click", syncNow);
  $("clear").addEventListener("click", function () {
    state.q = ""; $("q").value = ""; state.agents = []; state.project = ""; state.tag = ""; state.status = ""; state.starred = false; state.day = "";
    refresh();
  });
  document.addEventListener("keydown", function (e) {
    var typing = /INPUT|TEXTAREA/.test(document.activeElement.tagName);
    if (e.key === "/" && !typing) { e.preventDefault(); $("q").focus(); return; }
    if (e.key === "Escape" && document.activeElement === $("q")) { $("q").blur(); return; }
    if (typing) return;
    if (e.key === "j" || e.key === "k" || e.key === "ArrowDown" || e.key === "ArrowUp") {
      var i = cache.rows.findIndex(function (r) { return r.key === state.sel; });
      var n = i + (e.key === "j" || e.key === "ArrowDown" ? 1 : -1);
      if (n >= 0 && n < cache.rows.length) {
        e.preventDefault();
        select(cache.rows[n].key, cache.rows[n].hit_seq);
        var node = document.querySelector('.item[data-key="' + CSS.escape(cache.rows[n].key) + '"]');
        if (node) node.scrollIntoView({ block: "nearest" });
      }
    }
    if (e.key === "c" && cache.detail && cache.detail.resume) copy(cache.detail.resume, "Resume command copied");
  });

  // exposed for scripted demos and tests
  window.agentattic = { state: state, refresh: refresh, select: select, replay: replay, setQuery: function (q) { $("q").value = q; state.q = q; state.sel = null; return refresh(); } };

  var params = new URLSearchParams(location.search);
  if (params.get("q")) { state.q = params.get("q"); $("q").value = state.q; }
  if (location.hash.length > 1) state.sel = decodeURIComponent(location.hash.slice(1));
  renderDetailEmpty();
  loadStats().then(loadFacets).then(function () {
    var initial = state.sel;
    return refresh().then(function () { if (initial) select(initial); });
  }).catch(function (e) { toast(e.message); });
  setInterval(function () { loadStats(); }, 30000);
})();
