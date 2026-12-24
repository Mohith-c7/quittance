/* Mockup behaviour only: theme, density, peek, run selection, palette and keys. No network, no framework.
   In the product this is React on native dialog, details and popover elements; the server stays the only authority. */
(function () {
  "use strict";
  var root = document.documentElement;
  var store = {
    get: function (k) { try { return localStorage.getItem(k); } catch (e) { return null; } },
    set: function (k, v) { try { localStorage.setItem(k, v); } catch (e) { /* private mode: not kept */ } }
  };
  var asked = /[?&]theme=(light|dark)/.exec(location.search);
  var theme = asked ? asked[1] : store.get("q-theme");
  if (theme) root.dataset.theme = theme;
  if (store.get("q-density") === "compact") root.dataset.density = "compact";

  document.addEventListener("DOMContentLoaded", function () {
    var $ = function (s, r) { return (r || document).querySelector(s); };
    var $$ = function (s, r) { return Array.prototype.slice.call((r || document).querySelectorAll(s)); };
    var on = function (el, ev, fn) { if (el) el.addEventListener(ev, fn); };
    var remember = function (hash) { history.replaceState(null, "", hash || location.pathname.split("/").pop() + location.search); };

    on($("#theme"), "click", function () {
      var dark = root.dataset.theme ? root.dataset.theme === "dark" : matchMedia("(prefers-color-scheme: dark)").matches;
      root.dataset.theme = dark ? "light" : "dark";
      store.set("q-theme", root.dataset.theme);
    });
    on($("#menu"), "click", function () {
      var open = $("#nav").classList.toggle("open");
      this.setAttribute("aria-expanded", String(open));
    });
    on($("#density"), "click", function () {
      var compact = root.dataset.density !== "compact";
      if (compact) root.dataset.density = "compact"; else delete root.dataset.density;
      this.setAttribute("aria-pressed", String(compact));
      store.set("q-density", compact ? "compact" : "");
    });

    $$(".copy, [data-copy]").forEach(function (b) {
      on(b, "click", function () {
        var label = $(".vh", b);
        var done = function (t) {
          if (label) label.textContent = t;
          b.classList.toggle("copied", t === "Copied");
          setTimeout(function () { b.classList.remove("copied"); }, 1600);
        };
        if (!navigator.clipboard) { done("Copy is not available here"); return; }
        navigator.clipboard.writeText(b.dataset.copy).then(function () { done("Copied"); }, function () { done("Could not copy"); });
      });
    });

    /* case queue: peek */
    var rows = $$("tr.c"), split = $(".split"), peek = $("#peek");
    var settled = false;
    function columns() { var n = $$(".cases thead th").filter(function (h) { return getComputedStyle(h).display !== "none"; }).length; $$(".cases .g th").forEach(function (t) { t.colSpan = n; }); }
    function close() {
      if (!peek || peek.hidden) return false;
      peek.hidden = true; split.classList.remove("peeking"); columns();
      var sel = $("tr.c.sel"); rows.forEach(function (r) { r.classList.remove("sel"); });
      if (sel) $(".title a", sel).focus();
      remember(); return true;
    }
    function show(id, focus) {
      var row = document.getElementById("row-" + id); if (!row) return;
      rows.forEach(function (r) { r.classList.toggle("sel", r === row); });
      $$("#peek article").forEach(function (a) { a.hidden = a.id !== "peek-" + id; });
      peek.classList.toggle("enter", settled && peek.hidden);
      peek.hidden = false; split.classList.add("peeking"); columns();
      remember("#case=" + id);
      if (focus) { row.scrollIntoView({ block: "nearest" }); $(".title a", row).focus(); }
    }
    rows.forEach(function (r) {
      var id = r.id.slice(4);
      on(r, "click", function (e) {
        if (e.ctrlKey || e.metaKey || e.target.closest("input, .btn[href]")) return;
        e.preventDefault(); show(id);
      });
    });
    $$("[data-close]").forEach(function (b) { on(b, "click", close); });
    function step(d) {
      if (!rows.length) return;
      var i = rows.findIndex(function (r) { return r.classList.contains("sel"); });
      show(rows[Math.max(0, Math.min(rows.length - 1, i + d))].id.slice(4), true);
    }
    $$("[data-step]").forEach(function (b) { on(b, "click", function () { step(Number(b.dataset.step)); }); });
    if (rows.length) { columns(); on(window, "resize", columns); }
    if (peek) {
      var m = /case=(\w+)/.exec(location.hash);
      if (m) show(m[1]);
      settled = true;
    }

    /* a letter or a button opens the form; only the form writes */
    var form = $("#propose");
    function act(name) {
      var art = $("#peek article:not([hidden])"); if (!art || peek.hidden) return;
      var b = $('[data-act="' + name + '"]', art); if (!b) return;
      if (name === "propose") { $("[data-case-line]", form).textContent = $("h2", art).textContent + ", " + $(".mono", art).textContent; form.showModal(); $("#pr-t").focus(); }
      else b.focus();
    }
    $$("[data-act=propose]").forEach(function (b) { on(b, "click", function () { act("propose"); }); });
    on(form, "keydown", function (e) { if (e.key === "Enter" && e.ctrlKey) form.close(); });

    /* case detail: choose a run */
    var runs = $$(".run");
    function pick(n) {
      runs.forEach(function (b) { b.setAttribute("aria-pressed", String(b.dataset.run === n)); });
      $$(".receipt").forEach(function (r) { r.hidden = r.id !== "run-" + n; });
      $$(".witness td").forEach(function (c) { c.classList.toggle("on", c.dataset.run === n); });
    }
    runs.forEach(function (b) { on(b, "click", function () { pick(b.dataset.run); remember("#run=" + b.dataset.run); }); });
    if (runs.length) { var h = /run=(\d)/.exec(location.hash); pick(h ? h[1] : "6"); }
    $$("[data-goto-run]").forEach(function (a) { on(a, "click", function () { pick(a.dataset.gotoRun); }); });
    $$("[data-entries]").forEach(function (b) {
      on(b, "click", function () {
        $(".record").classList.toggle("states", b.dataset.entries === "states");
        $$("[data-entries]").forEach(function (x) { x.setAttribute("aria-pressed", String(x === b)); });
      });
    });

    /* palette and shortcut list */
    var pal = $("#palette"), keys = $("#keys");
    function openPalette() { pal.showModal(); $(".q", pal).value = ""; filter(""); }
    function filter(q) {
      var n = 0;
      $$("li", pal).forEach(function (li) { var hit = li.textContent.toLowerCase().indexOf(q.toLowerCase()) >= 0; li.hidden = !hit; if (hit) n++; });
      $(".empty", pal).hidden = n > 0;
    }
    $$("[data-palette]").forEach(function (b) { on(b, "click", openPalette); });
    on($(".q", pal), "input", function () { filter(this.value); });
    on($(".q", pal), "keydown", function (e) {
      if (e.key === "Enter") { var a = $("li:not([hidden]) a", pal); if (a) { e.preventDefault(); a.click(); } }
    });
    on(pal, "click", function (e) { if (e.target === pal || e.target.closest("a")) pal.close(); });
    $$("[data-keys]").forEach(function (b) { on(b, "click", function () { keys.showModal(); }); });

    document.addEventListener("keydown", function (e) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") { e.preventDefault(); if (!pal.open) openPalette(); return; }
      if (e.ctrlKey || e.metaKey || e.altKey || pal.open || keys.open || (form && form.open)) return;
      if (e.target.matches("input:not([type=checkbox]), select, textarea")) { if (e.key === "Escape") e.target.blur(); return; }
      if (e.key === "?") { keys.showModal(); }
      else if (e.key === "Escape") { close(); }
      else if (e.key === "j") { step(1); }
      else if (e.key === "k") { step(-1); }
      else if (e.key === "p") { e.preventDefault(); act("propose"); }
      else if (e.key === "f") { act("claim"); }
      else if (e.key === "a") { act("approve"); }
      else if (e.key === "x") { var pick1 = $("tr.c.sel input"); if (pick1) pick1.checked = !pick1.checked; }
      else if (e.key === "Enter" && e.target.closest(".title")) { e.preventDefault(); location.href = "case-detail.html"; }
      else if (e.key === "/" && $(".query")) { e.preventDefault(); $(".query").focus(); }
    });
  });
})();
