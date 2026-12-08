/* DSO & Receivables Aging Tracker — the local interface.
 *
 * Every figure on this page is worked out by the Go package behind /api. This
 * file reads the answers and draws them; it computes no ageing, no DSO and no
 * share of its own, so there is no second copy of the arithmetic to drift out
 * of step with the one that is tested.
 *
 * Amounts arrive as whole paise or centavos — integers — and are only ever
 * split into major and minor units for display. No amount passes through a
 * floating-point sum anywhere in this file.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a customer name or an invoice number is whatever the owner typed, and it goes
 * into the page as text and never as markup. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  /* ---------- money and numbers ---------- */

  // Amounts come over the wire as integer minor units. groupIndian puts the
  // separators where an Indian reader expects them — 1,23,45,678 — and
  // groupPlain where a Philippine one does: 12,345,678.
  function groupPlain(digits) {
    var out = "";
    var i = digits.length;
    while (i > 3) {
      out = "," + digits.slice(i - 3, i) + out;
      i -= 3;
    }
    return digits.slice(0, i) + out;
  }

  function groupIndian(digits) {
    if (digits.length <= 3) return digits;
    var head = digits.slice(0, digits.length - 3);
    var tail = digits.slice(digits.length - 3);
    var out = "";
    while (head.length > 2) {
      out = "," + head.slice(head.length - 2) + out;
      head = head.slice(0, head.length - 2);
    }
    return head + out + "," + tail;
  }

  function symbol() { return (state && state.settings.currency === "PHP") ? "₱" : "₹"; }

  // money renders integer minor units. The split is integer arithmetic, so a
  // large total is exact: 1234567890 paise reads 1,23,45,678.90 and not a
  // rounded approximation of it.
  function money(minor, withSymbol) {
    var negative = minor < 0;
    var n = negative ? -minor : minor;
    var major = String(Math.floor(n / 100));
    var cents = String(n % 100);
    if (cents.length < 2) cents = "0" + cents;
    var grouped = (state && state.settings.currency === "PHP") ? groupPlain(major) : groupIndian(major);
    return (negative ? "-" : "") + (withSymbol === false ? "" : symbol() + " ") + grouped + "." + cents;
  }

  // days renders tenths of a day: 473 reads 47.3.
  function days(tenths) {
    var negative = tenths < 0;
    var n = negative ? -tenths : tenths;
    return (negative ? "-" : "") + Math.floor(n / 10) + "." + (n % 10);
  }

  // pct renders hundredths of a per cent: 3750 reads 37.5%.
  function pct(bp) {
    var whole = Math.round(bp / 10);
    return (whole / 10).toFixed(1) + "%";
  }

  // widthClass is the share bar's fill, in five-per-cent steps.
  function widthClass(bp) {
    var step = Math.round(bp / 500) * 5;
    if (step < 0) step = 0;
    if (step > 100) step = 100;
    return "w" + step;
  }

  function shareCell(bp, red) {
    var cell = el("td", "num");
    var wrap = el("div", "sharebar");
    var bar = el("span", "bar");
    bar.appendChild(el("i", widthClass(bp) + (red ? " red" : "")));
    wrap.appendChild(el("span", null, pct(bp)));
    wrap.appendChild(bar);
    cell.appendChild(wrap);
    return cell;
  }

  function num(text) { return el("td", "num", text); }

  function statusChip(position) {
    if (position.status === "overdue") {
      return el("span", "chip red", position.daysOverdue + (position.daysOverdue === 1 ? " day late" : " days late"));
    }
    if (position.status === "paid") return el("span", "chip green", "Paid");
    if (position.status === "future") return el("span", "chip grey", "Not yet raised");
    return el("span", "chip amber", "Open");
  }

  /* ---------- state the page keeps ---------- */

  var state = null;       // the last /api/state payload
  var report = null;      // the last /api/report payload
  var MAXROWS = 300;      // rows drawn in the long tables; the CSV carries all

  function asOf() { return byId("asof").value || undefined; }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      var panel = byId("panel-" + button.getAttribute("data-tab"));
      if (panel) panel.hidden = !on;
    });
    flash("");
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- where the cash is ---------- */

  function drawDSOPanel() {
    var host = byId("dso-primary");
    clear(host);
    var dso = report.dso;

    if (!dso.computable) {
      var flat = el("div", "result-primary flat");
      flat.appendChild(el("p", "k", "Days sales outstanding, as of " + report.asOf));
      flat.appendChild(el("p", "v", "Cannot be worked out"));
      flat.appendChild(el("p", "sub", "Nothing was invoiced in the " + dso.windowDays +
        " days to " + report.asOf + ", so there is no sales figure to divide by. A number here would be invented."));
      host.appendChild(flat);
      return;
    }

    var box = el("div", "result-primary");
    box.appendChild(el("p", "k", "Days sales outstanding, as of " + report.asOf +
      " · " + dso.windowDays + "-day window"));
    box.appendChild(el("p", "v", days(dso.days) + " days"));
    box.appendChild(el("p", "sub", "On average your money is sitting with customers for " + days(dso.days) +
      " days after you invoice. " + days(dso.bestPossible) + " of those days is the credit you chose to give; " +
      days(dso.delinquent) + " is customers paying later than you agreed."));

    var pieces = el("dl", "pieces");
    [
      ["Owed to you", money(dso.receivables)],
      ["Invoiced in the window", money(dso.sales)],
      ["Best possible DSO", days(dso.bestPossible) + " days"],
      ["Added by late payment", days(dso.delinquent) + " days"],
      ["By count-back", dso.countback.computable ? days(dso.countback.days) + " days" : "n/a"]
    ].forEach(function (pair) {
      var cell = el("div");
      cell.appendChild(el("dt", null, pair[0]));
      cell.appendChild(el("dd", null, pair[1]));
      pieces.appendChild(cell);
    });
    box.appendChild(pieces);
    host.appendChild(box);
  }

  function drawCounts() {
    var host = byId("cash-counts");
    clear(host);
    var s = report.snapshot;

    function count(tone, value, label, sub) {
      var card = el("div", "c " + tone);
      card.appendChild(el("div", "n", value));
      card.appendChild(el("div", "l", label));
      if (sub) card.appendChild(el("div", "s", sub));
      host.appendChild(card);
    }

    count("grey", money(s.outstanding), "Outstanding",
      s.openInvoices + (s.openInvoices === 1 ? " open invoice" : " open invoices"));
    count("red", money(s.overdue), "Overdue",
      s.overdueInvoices + (s.overdueInvoices === 1 ? " invoice" : " invoices") + " · " + pct(s.overdueShareBP) + " of the book");
    count("green", money(s.notYetDue), "Not yet due", "still inside its credit period");
    count(s.oldestDays > 0 ? "amber" : "grey", s.oldestDays + (s.oldestDays === 1 ? " day" : " days"),
      "Oldest overdue", s.oldestDays > 0 ? "past its due date" : "nothing past due");
  }

  function drawAging() {
    var body = byId("aging-table").querySelector("tbody");
    clear(body);
    var s = report.snapshot;
    byId("aging-empty").hidden = s.outstanding !== 0;
    byId("aging-table").parentNode.hidden = s.outstanding === 0;
    if (s.outstanding === 0) return;

    s.buckets.forEach(function (bucket, index) {
      var row = el("tr");
      var label = el("td");
      label.appendChild(document.createTextNode(bucket.label));
      if (index === 0) label.appendChild(el("span", "sub2", "payable through the whole of the due date"));
      row.appendChild(label);
      row.appendChild(num(bucket.invoices));
      row.appendChild(num(money(bucket.amount)));
      row.appendChild(shareCell(bucket.shareBP, index > 0));
      row.appendChild(el("td"));
      body.appendChild(row);
    });

    var total = el("tr", "total");
    total.appendChild(el("td", null, "Everything outstanding"));
    total.appendChild(num(s.openInvoices));
    total.appendChild(num(money(s.outstanding)));
    total.appendChild(num("100.0%"));
    total.appendChild(el("td"));
    body.appendChild(total);
  }

  function drawNotes() {
    var host = byId("cash-notes");
    clear(host);
    (report.notes || []).forEach(function (note) {
      host.appendChild(el("p", "note", note));
    });
  }

  /* ---------- worst offenders ---------- */

  function drawCustomers() {
    var table = byId("cust-table");
    var head = table.querySelector("thead tr");
    var body = table.querySelector("tbody");
    clear(head);
    clear(body);

    var rows = report.customers || [];
    byId("cust-empty").hidden = rows.length > 0;
    table.parentNode.hidden = rows.length === 0;
    if (!rows.length) { clear(byId("concentration")); return; }

    ["Customer", "Open", "Outstanding", "Overdue", "Share of overdue", "Running", "Oldest", "Weighted age", "Pays in"]
      .forEach(function (label, i) {
        head.appendChild(el("th", i === 0 ? null : "num", label));
      });

    rows.forEach(function (row) {
      var tr = el("tr", row.overdue > 0 ? "gone" : null);
      var name = el("td");
      name.appendChild(document.createTextNode(row.customer));
      if (row.contact) name.appendChild(el("span", "sub2", row.contact));
      tr.appendChild(name);
      tr.appendChild(num(row.openInvoices));
      tr.appendChild(num(money(row.outstanding)));
      tr.appendChild(num(row.overdue > 0 ? money(row.overdue) : "—"));
      tr.appendChild(shareCell(row.shareBP, true));
      tr.appendChild(num(pct(row.cumulativeShareBP)));
      tr.appendChild(num(row.oldestDays > 0 ? row.oldestDays + "d" : "—"));
      tr.appendChild(num(row.overdue > 0 ? days(row.weightedDaysOverdue) + "d" : "—"));
      if (row.settledInvoices > 0) {
        var habit = num(days(row.avgDaysLate) + "d");
        habit.appendChild(el("span", "sub2", "over " + row.settledInvoices + " settled"));
        tr.appendChild(habit);
      } else {
        var none = num("—");
        none.appendChild(el("span", "sub2", "none settled yet"));
        tr.appendChild(none);
      }
      body.appendChild(tr);
    });

    drawConcentration(rows);
  }

  function drawConcentration(rows) {
    var host = byId("concentration");
    clear(host);
    var owing = rows.filter(function (row) { return row.overdue > 0; });
    if (owing.length < 2) return;

    // How few customers hold most of the overdue money. The cumulative shares
    // come from the API; this only reads off where they cross 80 per cent.
    var at80 = 0;
    for (var i = 0; i < owing.length; i++) {
      at80 = i + 1;
      if (owing[i].cumulativeShareBP >= 8000) break;
    }
    var box = el("div", "conc");
    box.appendChild(el("strong", null, at80 + (at80 === 1 ? " customer" : " customers") +
      " of " + owing.length + " "));
    box.appendChild(document.createTextNode("hold " + pct(owing[at80 - 1].cumulativeShareBP) +
      " of everything overdue — " + money(owing.slice(0, at80).reduce(function (sum, row) {
        return sum + row.overdue;
      }, 0)) + ". That is where a morning on the phone is worth most."));
    host.appendChild(box);
  }

  /* ---------- collections list ---------- */

  function drawCollect() {
    var body = byId("collect-table").querySelector("tbody");
    clear(body);
    var list = report.overdue || [];
    byId("collect-empty").hidden = list.length > 0;
    byId("collect-table").parentNode.hidden = list.length === 0;
    byId("overdue-export").href = "api/overdue.csv" + query({ asOf: asOf() });
    if (!list.length) return;

    var buckets = report.snapshot.buckets || [];
    var lastCustomer = null;
    list.slice(0, MAXROWS).forEach(function (p) {
      var tr = el("tr");
      tr.appendChild(el("td", null, p.customer === lastCustomer ? "" : p.customer));
      if (p.customer !== lastCustomer && p.contact) {
        tr.firstChild.appendChild(el("span", "sub2", p.contact));
      }
      lastCustomer = p.customer;
      tr.appendChild(el("td", "mono", p.number));
      tr.appendChild(el("td", "mono", p.issuedOn));
      tr.appendChild(el("td", "mono", p.dueOn));
      tr.appendChild(num(p.daysOverdue));
      tr.appendChild(el("td", null, buckets[p.bucket] ? buckets[p.bucket].label : ""));
      tr.appendChild(num(money(p.amount, false)));
      tr.appendChild(num(p.received > 0 ? money(p.received, false) : "—"));
      tr.appendChild(num(money(p.balance, false)));
      body.appendChild(tr);
    });

    if (list.length > MAXROWS) {
      var more = el("tr");
      var cell = el("td", null, "Showing the first " + MAXROWS + " of " + list.length +
        " overdue invoices. The download carries all of them.");
      cell.colSpan = 9;
      more.appendChild(cell);
      body.appendChild(more);
    }

    var total = el("tr", "total");
    var label = el("td", null, "Total overdue");
    label.colSpan = 8;
    total.appendChild(label);
    total.appendChild(num(money(report.snapshot.overdue, false)));
    body.appendChild(total);
  }

  /* ---------- trend ---------- */

  function drawTrend() {
    var body = byId("trend-table").querySelector("tbody");
    clear(body);
    var points = report.trend || [];
    byId("trend-table").parentNode.hidden = points.length === 0;
    byId("trend-empty").hidden = points.length > 0;

    points.forEach(function (point) {
      var tr = el("tr");
      tr.appendChild(el("td", null, point.label));
      tr.appendChild(num(money(point.outstanding, false)));
      tr.appendChild(num(money(point.overdue, false)));
      tr.appendChild(shareCell(point.overdueShareBP, true));
      tr.appendChild(num(point.dsoComputable ? days(point.dso) : "n/a"));
      tr.appendChild(el("td"));
      body.appendChild(tr);
    });

    var host = byId("trend-change");
    clear(host);
    var change = report.change;
    if (!change.enough) return;

    var worse = change.dsoComputable ? change.dso > 0 : change.overdue > 0;
    var better = change.dsoComputable ? change.dso < 0 : change.overdue < 0;
    var box = el("div", "move " + (worse ? "worse" : better ? "better" : ""));
    box.appendChild(el("p", "k", "Since " + change.since));
    box.appendChild(el("p", "v", change.dsoComputable
      ? (change.dso === 0 ? "DSO is unchanged" :
        (change.dso > 0 ? "Customers are taking " + days(change.dso) + " days longer" :
          "Customers are paying " + days(-change.dso) + " days sooner"))
      : (change.overdue === 0 ? "Overdue money is unchanged" :
        (change.overdue > 0 ? "More money is overdue than at the start" :
          "Less money is overdue than at the start"))));

    var list = el("ul");
    [["Outstanding", change.outstanding], ["Overdue", change.overdue]].forEach(function (pair) {
      var item = el("li");
      item.appendChild(document.createTextNode(pair[0] + ": "));
      var value = el("span", pair[1] > 0 ? "up" : pair[1] < 0 ? "down" : null,
        (pair[1] > 0 ? "+" : "") + money(pair[1]));
      item.appendChild(value);
      list.appendChild(item);
    });
    box.appendChild(list);
    host.appendChild(box);
  }

  /* ---------- how DSO was worked out ---------- */

  function drawDSOWorkings() {
    var dso = report.dso;
    var simple = byId("dso-simple").querySelector("tbody");
    clear(simple);

    function line(label, value, className) {
      var tr = el("tr", className);
      tr.appendChild(el("td", null, label));
      tr.appendChild(num(value));
      simple.appendChild(tr);
    }

    line("Window", dso.windowDays + " days, " + dso.windowFrom + " to " + dso.windowTo);
    line("Invoiced inside the window", money(dso.sales) + " over " + dso.salesInvoices +
      (dso.salesInvoices === 1 ? " invoice" : " invoices"));
    line("Owed to you on " + report.asOf, money(dso.receivables));
    line("Of that, not yet due", money(report.snapshot.notYetDue));
    if (dso.computable) {
      line("DSO = owed ÷ sales × days in window", days(dso.days) + " days", "total");
      line("Best possible, if everyone paid on the due date", days(dso.bestPossible) + " days", "sub");
      line("Added by late payment", days(dso.delinquent) + " days", "sub");
    } else {
      line("DSO", "cannot be worked out — nothing was invoiced in the window", "total");
    }

    var body = byId("dso-countback").querySelector("tbody");
    clear(body);
    var steps = dso.countback.steps || [];
    byId("dso-countback").parentNode.hidden = steps.length === 0;
    steps.forEach(function (step) {
      var tr = el("tr");
      tr.appendChild(el("td", null, step.from + " to " + step.to));
      tr.appendChild(num(step.days));
      tr.appendChild(num(money(step.sales, false)));
      tr.appendChild(num(days(step.counted)));
      tr.appendChild(num(money(step.remaining, false)));
      body.appendChild(tr);
    });
    if (steps.length) {
      var total = el("tr", "total");
      total.appendChild(el("td", null, "DSO by count-back"));
      total.appendChild(el("td"));
      total.appendChild(el("td"));
      total.appendChild(num(days(dso.countback.days) + " days"));
      total.appendChild(el("td"));
      body.appendChild(total);
    }
  }

  /* ---------- the book ---------- */

  function drawBook(payload) {
    var body = byId("book-table").querySelector("tbody");
    clear(body);
    var list = payload.invoices || [];
    byId("book-empty").hidden = list.length > 0;
    byId("book-table").parentNode.hidden = list.length === 0;

    var counts = byId("book-counts");
    clear(counts);
    var tallies = { open: 0, overdue: 0, paid: 0, future: 0 };
    list.forEach(function (row) { tallies[row.status] += 1; });
    [["grey", list.length, "In the book"], ["amber", tallies.open, "Open, not yet due"],
      ["red", tallies.overdue, "Overdue"], ["green", tallies.paid, "Settled"]]
      .forEach(function (tile) {
        var card = el("div", "c " + tile[0]);
        card.appendChild(el("div", "n", tile[1]));
        card.appendChild(el("div", "l", tile[2]));
        counts.appendChild(card);
      });
    if (tallies.future > 0) {
      var card = el("div", "c grey");
      card.appendChild(el("div", "n", tallies.future));
      card.appendChild(el("div", "l", "Dated after " + payload.asOf));
      counts.appendChild(card);
    }

    var buckets = payload.buckets || [];
    list.slice(0, MAXROWS).forEach(function (row) {
      var tr = el("tr", row.status === "overdue" ? "gone" : null);
      var status = el("td");
      status.appendChild(statusChip(row));
      if (row.status === "overdue" && buckets[row.bucket]) {
        status.appendChild(el("span", "sub2", buckets[row.bucket].label));
      }
      tr.appendChild(status);
      tr.appendChild(el("td", "mono", row.number));
      var who = el("td", null, row.customer);
      if (row.contact) who.appendChild(el("span", "sub2", row.contact));
      tr.appendChild(who);
      tr.appendChild(el("td", "mono", row.issuedOn));
      tr.appendChild(el("td", "mono", row.dueOn));
      tr.appendChild(num(money(row.amount, false)));
      var received = num(row.received > 0 ? money(row.received, false) : "—");
      if (row.payments.length > 1) {
        received.appendChild(el("span", "sub2", row.payments.length + " payments"));
      }
      tr.appendChild(received);
      tr.appendChild(num(row.balance > 0 ? money(row.balance, false) : "—"));

      var acts = el("td", "acts");
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { fillInvoiceForm(row); });
      acts.appendChild(edit);
      if (row.received > 0) {
        var undo = el("button", null, "Undo payments");
        undo.type = "button";
        undo.addEventListener("click", function () {
          if (!window.confirm("Remove every payment recorded against " + row.number + "?")) return;
          api("DELETE", "api/payments" + query({ number: row.number }))
            .then(function () { flash("Payments against " + row.number + " removed.", "ok"); return refresh(); })
            .catch(fail);
        });
        acts.appendChild(undo);
      }
      var drop = el("button", "danger", "Delete");
      drop.type = "button";
      drop.addEventListener("click", function () {
        if (!window.confirm("Delete invoice " + row.number + " from the book?")) return;
        api("DELETE", "api/invoice" + query({ number: row.number }))
          .then(function () { flash("Invoice " + row.number + " deleted.", "ok"); return refresh(); })
          .catch(fail);
      });
      acts.appendChild(drop);
      tr.appendChild(acts);
      body.appendChild(tr);
    });

    if (list.length > MAXROWS) {
      var more = el("tr");
      var cell = el("td", null, "Showing the first " + MAXROWS + " of " + list.length +
        " invoices, in book order. Every figure on the other tabs is worked out over all of them.");
      cell.colSpan = 9;
      more.appendChild(cell);
      body.appendChild(more);
    }
  }

  function fillInvoiceForm(row) {
    byId("i-number").value = row.number;
    byId("i-customer").value = row.customer;
    byId("i-contact").value = row.contact || "";
    byId("i-issued").value = row.issuedOn;
    byId("i-due").value = row.dueOn;
    byId("i-amount").value = money(row.amount, false).replace(/,/g, "");
    byId("p-number").value = row.number;
    show("book");
    byId("i-number").focus();
    flash("Editing " + row.number + ". Saving keeps the payments already recorded against it.");
  }

  byId("inv-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("PUT", "api/invoice", {
      number: byId("i-number").value,
      customer: byId("i-customer").value,
      contact: byId("i-contact").value,
      issuedOn: byId("i-issued").value,
      dueOn: byId("i-due").value,
      amount: byId("i-amount").value
    })
      .then(function (saved) {
        flash("Saved invoice " + saved.number + ".", "ok");
        byId("inv-form").reset();
        return refresh();
      })
      .catch(fail);
  });

  byId("pay-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("POST", "api/payment", {
      number: byId("p-number").value,
      on: byId("p-on").value,
      amount: byId("p-amount").value
    })
      .then(function (saved) {
        flash("Recorded against " + saved.number + ".", "ok");
        byId("p-amount").value = "";
        return refresh();
      })
      .catch(fail);
  });

  /* ---------- settings ---------- */

  function drawSettings() {
    var s = state.settings;
    byId("s-currency").value = s.currency;
    byId("s-buckets").value = s.bucketEdges.join(", ");
    byId("s-window").value = s.dsoWindowDays;
    byId("s-terms").value = s.defaultTermsDays;
    byId("s-trend").value = s.trendMonths;
    byId("i-amount-pre").textContent = symbol();
    byId("data-file").textContent = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;
  }

  function settingsFromForm() {
    var edges = [];
    var bad = null;
    byId("s-buckets").value.split(/[,\s]+/).forEach(function (part) {
      if (!part) return;
      if (!/^\d+$/.test(part)) { bad = part; return; }
      edges.push(Number(part));
    });
    if (bad !== null) throw new Error("\"" + bad + "\" is not a whole number of days. Write the edges like 30, 60, 90.");
    return {
      currency: byId("s-currency").value,
      bucketEdges: edges,
      dsoWindowDays: Number(byId("s-window").value),
      defaultTermsDays: Number(byId("s-terms").value),
      trendMonths: Number(byId("s-trend").value)
    };
  }

  function saveSettings(settings) {
    api("PUT", "api/settings", settings)
      .then(function (fresh) {
        state = fresh;
        drawSettings();
        flash("Settings saved.", "ok");
        return refresh(true);
      })
      .catch(fail);
  }

  byId("settings-save").addEventListener("click", function () {
    try { saveSettings(settingsFromForm()); } catch (err) { fail(err); }
  });

  byId("settings-reset").addEventListener("click", function () { saveSettings(state.defaults); });

  byId("clear-book").addEventListener("click", function () {
    if (!window.confirm("Delete every invoice in the book? Your data file is the only copy.")) return;
    api("DELETE", "api/invoices")
      .then(function (result) {
        flash(result.removed + " invoices deleted.", "ok");
        return refresh();
      })
      .catch(fail);
  });

  /* ---------- import ---------- */

  byId("import-run").addEventListener("click", function () {
    var input = byId("import-file");
    if (!input.files || !input.files.length) { flash("Choose a CSV file first.", "bad"); return; }
    var button = byId("import-run");
    button.disabled = true;
    var reader = new FileReader();
    reader.onload = function () {
      fetch("api/import" + query({ mode: byId("import-mode").value, dateOrder: byId("import-order").value }), {
        method: "POST",
        headers: { "Content-Type": "text/csv" },
        body: reader.result
      })
        .then(function (response) {
          return response.json().then(function (payload) {
            if (response.ok) return payload;
            var err = new Error(payload.error || ("the tool returned " + response.status));
            err.warnings = payload.warnings;
            throw err;
          });
        })
        .then(function (result) {
          drawImportReport(result.read + " invoices read · " + result.added + " new · " +
            result.updated + " updated · the book now holds " + result.invoices + ".", result.warnings);
          flash("Import finished.", "ok");
          return refresh();
        })
        .catch(function (err) {
          drawImportReport(null, err && err.warnings);
          fail(err);
        })
        .then(function () { button.disabled = false; });
    };
    reader.onerror = function () {
      button.disabled = false;
      flash("That file could not be read.", "bad");
    };
    reader.readAsText(input.files[0]);
  });

  function drawImportReport(summary, warnings) {
    var host = byId("import-report");
    clear(host);
    if (summary) host.appendChild(el("p", "note", summary));
    if (warnings && warnings.length) {
      host.appendChild(el("p", "hint", warnings.length === 1
        ? "One row needs your attention:" : warnings.length + " rows need your attention:"));
      var list = el("ul", "warn-list");
      warnings.forEach(function (warning) { list.appendChild(el("li", null, warning)); });
      host.appendChild(list);
    }
  }

  /* ---------- wiring ---------- */

  function loadReport() {
    return api("GET", "api/report" + query({ asOf: asOf() })).then(function (fresh) {
      report = fresh;
      drawDSOPanel();
      drawCounts();
      drawAging();
      drawNotes();
      drawCustomers();
      drawCollect();
      drawTrend();
      drawDSOWorkings();
    });
  }

  function loadBook() {
    return api("GET", "api/invoices" + query({ asOf: asOf() })).then(drawBook);
  }

  // refresh reloads the state, then every view. Pass true when the caller has
  // already refreshed the state itself.
  function refresh(haveState) {
    var first = haveState ? Promise.resolve() : api("GET", "api/state").then(function (fresh) {
      state = fresh;
      drawSettings();
    });
    return first.then(function () {
      return Promise.all([loadReport(), loadBook()]);
    }).catch(fail);
  }

  byId("asof").addEventListener("change", function () { refresh(true); });

  byId("asof-reset").addEventListener("click", function () {
    byId("asof").value = state.today;
    refresh(true);
  });

  byId("collect-print").addEventListener("click", function () { window.print(); });

  api("GET", "api/state")
    .then(function (fresh) {
      state = fresh;
      byId("asof").value = fresh.today;
      byId("asof").max = fresh.today;
      byId("i-issued").value = fresh.today;
      byId("p-on").value = fresh.today;
      byId("p-on").max = fresh.today;
      drawSettings();
      return refresh(true);
    })
    .catch(function (err) {
      flash("The tool could not be reached: " + (err.message || err), "bad");
    });
})();
