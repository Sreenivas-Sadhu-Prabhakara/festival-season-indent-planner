/* Festival & Season Indent Planner — the local interface.
 *
 * Every figure is worked out by the Go package behind /api. This file draws
 * the answers. Money and quantities arrive as decimal strings and are only
 * ever regrouped for display — never parsed into a float and never added up
 * here. Everything goes into the page through textContent, never innerHTML. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (method !== "GET") {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body === undefined ? {} : body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool answered " + response.status));
        return payload;
      }, function () { throw new Error("the tool answered " + response.status + " with something unreadable"); });
    });
  }

  /* ---------- display formatting: string regrouping only ---------- */

  var currency = "INR";
  function groupDigits(digits) {
    if (digits.length <= 3) return digits;
    var head = digits.slice(0, -3), tail = digits.slice(-3), step = currency === "PHP" ? 3 : 2, parts = [];
    while (head.length > step) { parts.unshift(head.slice(-step)); head = head.slice(0, -step); }
    parts.unshift(head);
    return parts.concat([tail]).join(",");
  }
  function num(dec) {
    var s = String(dec), neg = s.charAt(0) === "-";
    if (neg) s = s.slice(1);
    var bits = s.split(".");
    return (neg ? "-" : "") + groupDigits(bits[0]) + (bits[1] ? "." + bits[1] : "");
  }
  function money(dec) {
    var s = String(dec), neg = s.charAt(0) === "-";
    return (neg ? "-" : "") + (currency === "PHP" ? "₱" : "₹") + num(neg ? s.slice(1) : s);
  }
  function qty(dec, unit) { return num(dec) + (unit ? " " + unit : ""); }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + button.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    if (name === "indent") loadIndent();
  }
  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- state ---------- */

  var state = null;

  function loadState() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      currency = s.currency;
      byId("data-file").textContent = s.dataFile;
      byId("data-file-full").textContent = s.dataFile;
      Array.prototype.forEach.call(document.querySelectorAll(".cur-hint"), function (n) {
        n.textContent = "in " + (s.currency === "PHP" ? "pesos" : "rupees") + ", up to two decimals";
      });
      fillPlanForm(s.plan, s.saved, s.defaults);
      drawSkuList();
      return s;
    });
  }

  /* ---------- plan form ---------- */

  var planFields = { name: "p-name", market: "p-market", currency: "p-currency", lastFrom: "p-lastfrom", lastTo: "p-lastto",
    thisFrom: "p-thisfrom", thisTo: "p-thisto", growth: "p-growth", budget: "p-budget", shortfall: "p-shortfall", clearWeeks: "p-weeks" };

  function fillPlanForm(plan, saved, defaults) {
    Object.keys(planFields).forEach(function (key) { byId(planFields[key]).value = plan[key] || ""; });
    if (!saved) byId("p-growth").value = "";
    if (!byId("p-shortfall").value) byId("p-shortfall").value = defaults.shortfall.replace("%", "");
    if (!byId("p-weeks").value) byId("p-weeks").value = defaults.clearWeeks;
    byId("p-currency").disabled = state.skus.length > 0;
  }

  byId("p-market").addEventListener("change", function () {
    if (state && state.skus.length === 0) byId("p-currency").value = byId("p-market").value === "PH" ? "PHP" : "INR";
  });

  byId("plan-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var body = {};
    Object.keys(planFields).forEach(function (key) { body[key] = byId(planFields[key]).value; });
    api("PUT", "api/plan", body).then(function (s) {
      return loadState().then(function () {
        var msg = "Plan saved.";
        if (s.ownGrowth && s.ownGrowth.length) {
          msg += " " + s.ownGrowth.length + " item(s) keep their own growth figure and did not change: " + s.ownGrowth.join(", ") + ".";
        }
        flash(msg, "ok");
      });
    }).catch(fail);
  });

  /* ---------- item form ---------- */

  var skuFields = { was: "s-was", code: "s-code", name: "s-name", unit: "s-unit", caseSize: "s-case", caseCost: "s-cost",
    lastSold: "s-sold", ownEstimate: "s-estimate", ranOutOn: "s-ranout-on", weekly: "s-weekly", onHand: "s-onhand",
    onOrder: "s-onorder", growth: "s-growth", perishable: "s-perish", shelfLife: "s-shelf" };

  function syncToggles() {
    byId("s-ranout-field").hidden = !byId("s-ranout").checked;
    byId("s-shelf-field").hidden = byId("s-perish").value !== "yes";
    byId("s-save").textContent = byId("s-was").value ? "Save the changes" : "Add this item";
  }
  byId("s-ranout").addEventListener("change", syncToggles);
  byId("s-perish").addEventListener("change", syncToggles);

  function fillSkuForm(sku) {
    Object.keys(skuFields).forEach(function (key) { byId(skuFields[key]).value = sku ? (sku[key] || "") : ""; });
    byId("s-ranout").checked = !!(sku && sku.ranOut);
    if (!sku) byId("s-onorder").value = "0";
    syncToggles();
  }
  byId("s-clear").addEventListener("click", function () { fillSkuForm(null); flash(""); });

  byId("sku-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var body = {};
    Object.keys(skuFields).forEach(function (key) { body[key] = byId(skuFields[key]).value; });
    body.ranOut = byId("s-ranout").checked;
    if (!body.ranOut) body.ranOutOn = "";
    if (body.perishable !== "yes") body.shelfLife = "";
    var editing = !!body.was;
    api("PUT", "api/sku", body).then(function (saved) {
      fillSkuForm(null);
      return loadState().then(function () {
        flash((editing ? "Saved " : "Added ") + saved.code + ". " + state.skus.length + " item(s) on the list.", "ok");
      });
    }).catch(fail);
  });

  function drawSkuList() {
    var host = byId("sku-list");
    clear(host);
    byId("sku-count").textContent = state.skus.length ? "(" + state.skus.length + ")" : "";
    if (!state.skus.length) {
      host.appendChild(el("p", "empty", "Nothing on the list yet. Add the items you are thinking of buying for the festival, one at a time."));
      return;
    }
    state.skus.forEach(function (sku) {
      var card = el("div", "item");
      var head = el("div", "head");
      head.appendChild(el("span", "code", sku.code));
      head.appendChild(el("span", "name", sku.name));
      card.appendChild(head);
      var dl = el("dl");
      pair(dl, "Sold last festival", sku.lastSold === "0" && sku.ownEstimate ? "0 · your estimate " + qty(sku.ownEstimate, sku.unit) : qty(sku.lastSold, sku.unit) + (sku.ranOut ? " · ran out " + sku.ranOutOn : ""));
      pair(dl, "Normal week", qty(sku.weekly, sku.unit));
      pair(dl, "On hand · on order", num(sku.onHand) + " · " + qty(sku.onOrder, sku.unit));
      pair(dl, "Case", qty(sku.caseSize, sku.unit) + " at " + money(sku.caseCost));
      pair(dl, "Keeps", sku.perishable === "yes" ? sku.shelfLife + " days" : "for months");
      if (sku.growth) pair(dl, "Own growth", sku.growth + "%");
      card.appendChild(dl);
      var acts = el("div", "acts");
      var edit = el("button", "", "Edit");
      edit.type = "button";
      edit.setAttribute("aria-label", "Edit " + sku.code);
      edit.addEventListener("click", function () { fillSkuForm(sku); byId("s-code").focus(); flash("Editing " + sku.code + ".", ""); });
      var del = el("button", "danger", "Remove");
      del.type = "button";
      del.setAttribute("aria-label", "Remove " + sku.code);
      del.addEventListener("click", function () {
        if (!window.confirm("Remove " + sku.code + " (" + sku.name + ") from the plan?")) return;
        api("DELETE", "api/sku?code=" + encodeURIComponent(sku.code)).then(function () {
          return loadState().then(function () { flash("Removed " + sku.code + ".", "ok"); });
        }).catch(fail);
      });
      acts.appendChild(edit);
      acts.appendChild(del);
      card.appendChild(acts);
      host.appendChild(card);
    });
  }

  function pair(dl, label, value, className) {
    var div = el("div");
    div.appendChild(el("dt", "", label));
    div.appendChild(el("dd", className || "", value));
    dl.appendChild(div);
  }

  /* ---------- the indent ---------- */

  function loadIndent() {
    return api("GET", "api/indent").then(drawIndent).catch(fail);
  }

  function count(host, label, value, tone) {
    var c = el("div", "c" + (tone ? " " + tone : ""));
    c.appendChild(el("div", "n", value));
    c.appendChild(el("div", "l", label));
    host.appendChild(c);
  }

  function drawIndent(r) {
    var answer = byId("indent-answer"), body = byId("indent-body");
    clear(answer); clear(body);
    currency = r.currency;
    var tone = !r.ready ? "unknown" : (!r.hasCash ? "open" : (r.capped ? "capped" : "fits"));
    var box = el("div", "verdict " + tone);
    box.appendChild(el("p", "k", r.ready ? "The indent" : "Not sized yet"));
    box.appendChild(el("p", "v", r.headline));
    if (!r.ready) {
      var ul = el("ul");
      r.missing.forEach(function (m) { ul.appendChild(el("li", "", "Needs " + m + " — under Festival & cash.")); });
      box.appendChild(ul);
    }
    answer.appendChild(box);
    var lines = r.safe.length + r.risky.length + r.unsized.length;
    byId("indent-actions").hidden = !r.ready || lines === 0;
    if (!r.ready || lines === 0) return;

    var counts = el("div", "counts");
    count(counts, r.hasCash ? "Funded indent" : "Full indent (no cash limit)", money(r.fundedCost));
    if (r.hasCash) {
      count(counts, "Cash available", money(r.budget));
      if (r.capped) count(counts, "Cut by the cash limit", money(r.cutCost), "bad");
      else count(counts, "Cash left", money(r.left), "ok");
    }
    count(counts, "On repeat-sellers", money(r.safeCost), "ok");
    count(counts, "On risky one-offs", money(r.riskyCost), "warn");
    count(counts, "Dead stock at cost if the season is bad", money(r.riskyBad), "warn");
    body.appendChild(counts);

    if (r.warnings.length) {
      var warn = el("ul", "warnings");
      r.warnings.forEach(function (w) { warn.appendChild(el("li", "", w)); });
      body.appendChild(warn);
    }
    var rules = el("details", "rules");
    rules.appendChild(el("summary", "", "The rules this indent was worked out by"));
    var ol = el("ol", "rules");
    r.rules.forEach(function (t) { ol.appendChild(el("li", "", t)); });
    rules.appendChild(ol);
    body.appendChild(rules);

    group(body, "Not sized — nothing ordered", r.unsized, "These could not be sized from what you typed. They are not in the totals. Fix each one under Items.");
    group(body, "Repeat-sellers", r.safe, "Leftover from these goes back into normal trade, so they are rounded up to whole cases and funded first.");
    group(body, "Risky one-offs", r.risky, "Leftover from these may sit until next year. They are rounded down and funded only from cash left after the repeat-sellers.");
  }

  function group(host, title, lines, note) {
    if (!lines.length) return;
    var h = el("h3", "group", title);
    var total = 0;
    lines.forEach(function (l) { total += l.funded; });
    h.appendChild(el("span", "sum", lines.length + " item(s) · " + total + " case(s)"));
    host.appendChild(h);
    host.appendChild(el("p", "groupnote", note));
    lines.forEach(function (l) { host.appendChild(card(l)); });
  }

  var statusLabel = { safe: "repeat-seller", risky: "risky one-off", unsized: "not sized" };

  function card(l) {
    var c = el("div", "item " + l.status);
    var head = el("div", "head");
    head.appendChild(el("span", "chip " + l.status, statusLabel[l.status]));
    head.appendChild(el("span", "code", l.code));
    head.appendChild(el("span", "name", l.name));
    if (l.status !== "unsized") {
      head.appendChild(el("span", "order", "Order " + l.funded + (l.funded === 1 ? " case" : " cases") + " · " + money(l.cost)));
    }
    c.appendChild(head);
    if (l.status !== "unsized") {
      var dl = el("dl");
      pair(dl, "Sold last festival", qty(l.lastSold, l.unit));
      if (l.censored || l.ownGuess) pair(dl, l.ownGuess ? "Your estimate" : "Estimated demand", qty(l.base, l.unit));
      pair(dl, "Growth", (l.growthBP > 0 ? "+" : "") + (l.growthBP / 100) + "%" + (l.growthOwn ? " (its own)" : ""));
      pair(dl, "Forecast", qty(l.forecast, l.unit));
      pair(dl, "On hand + on order", num(l.onHand) + (l.onOrder === "0" ? "" : " + " + num(l.onOrder)) + " " + l.unit);
      pair(dl, "Need", qty(l.need, l.unit));
      pair(dl, "Case", qty(l.caseSize, l.unit) + " at " + money(l.caseCost));
      pair(dl, "Cases", l.funded + (l.funded !== l.proposed ? " of " + l.proposed + " proposed" : ""));
      pair(dl, "Units ordered", qty(l.units, l.unit));
      pair(dl, "Covers forecast", l.coverPct < 0 ? "—" : l.coverPct + "%", l.short !== "0" ? "short" : "");
      if (l.short !== "0") pair(dl, "Short of forecast", qty(l.short, l.unit), "short");
      pair(dl, "Bad-season leftover", qty(l.badLeftover, l.unit) + " · " + money(l.badValue) + " at cost");
      pair(dl, "Sells off in", l.clearDays < 0 ? "never — no normal sale" : (l.clearDays === 0 ? "nothing left over" : l.clearDays + " days"));
      c.appendChild(dl);
    }
    var why = el("ul", "why");
    l.reasons.forEach(function (r) { why.appendChild(el("li", r.kind, r.text)); });
    if (l.rounding) why.appendChild(el("li", "info", l.rounding));
    if (l.cut) why.appendChild(el("li", "cut", l.cut));
    c.appendChild(why);
    return c;
  }

  byId("print").addEventListener("click", function () { window.print(); });

  loadState().then(loadIndent).catch(fail);
})();
