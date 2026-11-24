/* Calendar Sync Guard — the local interface.
   Talks only to /api on this same loopback address. No other origin is
   contacted, and every date and every clash on screen is worked out by the
   binary, so the browser never does calendar arithmetic of its own. */
(function () {
  "use strict";

  var el = function (id) { return document.getElementById(id); };
  var state = null;
  var report = null;

  /* ───────── theme ───────── */
  (function theme() {
    var root = document.documentElement;
    var button = document.querySelector("[data-themer]");
    if (!button) { return; }
    function stored() { try { return localStorage.getItem("omsme-theme"); } catch (e) { return null; } }
    function current() {
      var set = root.getAttribute("data-theme");
      if (set) { return set; }
      return (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches) ? "dark" : "light";
    }
    function paint() {
      var dark = current() === "dark";
      button.textContent = dark ? "☀ Light" : "☾ Dark";
      button.setAttribute("aria-label", dark ? "Switch to light theme" : "Switch to dark theme");
    }
    paint();
    button.addEventListener("click", function () {
      var next = current() === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      try { localStorage.setItem("omsme-theme", next); } catch (e) { /* private window */ }
      paint();
    });
    if (window.matchMedia) {
      window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", function () {
        if (!stored()) { paint(); }
      });
    }
  }());

  /* ───────── tabs ───────── */
  var PANELS = ["check", "rooms", "calendars", "settings"];
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });
  function show(name) {
    tabs.forEach(function (button) {
      button.setAttribute("aria-pressed", button.getAttribute("data-tab") === name ? "true" : "false");
    });
    PANELS.forEach(function (panel) { el("panel-" + panel).hidden = panel !== name; });
    try { localStorage.setItem("ocsg-tab", name); } catch (e) { /* private window */ }
  }

  /* ───────── plumbing ───────── */
  function flash(message, level) {
    var box = el("flash");
    box.textContent = message || "";
    box.hidden = !message;
    if (level) { box.setAttribute("data-level", level); } else { box.removeAttribute("data-level"); }
  }

  function api(method, path, body) {
    var options = { method: method, headers: { "Accept": "application/json" } };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.text().then(function (text) {
        var parsed = null;
        try { parsed = text ? JSON.parse(text) : null; } catch (e) { parsed = null; }
        if (!response.ok) {
          throw new Error((parsed && parsed.error) || ("the tool answered " + response.status));
        }
        return parsed;
      });
    });
  }

  var MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

  /* pretty turns 2026-03-10 into 10 Mar 2026 without a date library and
     without a time zone: the string is split, never parsed as an instant. */
  function pretty(iso) {
    if (!iso) { return "—"; }
    var parts = String(iso).split("-");
    if (parts.length !== 3) { return iso; }
    var month = MONTHS[parseInt(parts[1], 10) - 1] || parts[1];
    return parseInt(parts[2], 10) + " " + month + " " + parts[0];
  }

  /* nightsLabel reads the half-open span the way a guest would: a span from
     the 10th to the 13th is the nights of the 10th to the 12th. */
  function nightsLabel(span) {
    if (!span || !span.from) { return "—"; }
    return pretty(span.from) + " → " + pretty(span.to);
  }

  function plural(n, one, many) { return n + " " + (n === 1 ? one : many); }

  function text(tag, value, className) {
    var node = document.createElement(tag);
    node.textContent = value === undefined || value === null ? "" : String(value);
    if (className) { node.className = className; }
    return node;
  }

  function clear(node) { while (node.firstChild) { node.removeChild(node.firstChild); } }

  function fillSelect(select, values, keep) {
    var previous = keep === undefined ? select.value : keep;
    clear(select);
    values.forEach(function (value) {
      var option = document.createElement("option");
      option.value = value;
      option.textContent = value;
      select.appendChild(option);
    });
    if (previous && values.indexOf(previous) >= 0) { select.value = previous; }
  }

  function asOfParam() {
    var value = el("asof").value;
    return value ? "?asOf=" + encodeURIComponent(value) : "";
  }

  /* ───────── setup ───────── */
  function loadState() {
    return api("GET", "/api/state").then(function (data) {
      state = data;
      el("data-file").textContent = data.dataFile.replace(/^.*\//, "");
      el("data-file").title = data.dataFile;
      el("data-path").textContent = data.dataFile;
      el("foot-room").textContent = data.settings.property || "";
      if (!el("asof").value) { el("asof").value = data.today; }

      el("property").value = data.settings.property || "";
      el("window-days").value = data.settings.windowDays;
      el("stale-days").value = data.settings.staleDays;
      el("short-gap").value = data.settings.shortGapNights;

      var roomNames = data.rooms.map(function (room) { return room.name; });
      var channelNames = data.channels.map(function (channel) { return channel.name; });
      fillSelect(el("feed-room"), roomNames);
      fillSelect(el("paste-room"), roomNames);
      fillSelect(el("feed-channel"), channelNames);
      fillSelect(el("paste-channel"), channelNames);

      drawChips("roomlist", data.rooms, "room");
      drawChips("channellist", data.channels, "channel");
      drawSuggestions();
      drawFeedList();
      drawLastScan();
    });
  }

  function drawChips(id, items, kind) {
    var list = el(id);
    clear(list);
    if (!items.length) {
      list.appendChild(text("li", kind === "room" ? "no rooms yet" : "no channels yet"));
      return;
    }
    items.forEach(function (item) {
      var row = document.createElement("li");
      row.appendChild(text("span", item.name));
      if (item.note) { row.appendChild(text("span", item.note, "note")); }
      var remove = text("button", "×");
      remove.type = "button";
      remove.title = "Remove " + item.name;
      remove.setAttribute("aria-label", "Remove " + item.name);
      remove.addEventListener("click", function () {
        api("DELETE", "/api/" + kind + "?name=" + encodeURIComponent(item.name))
          .then(function () { flash(item.name + " removed.", "ok"); return loadState(); })
          .catch(function (error) { flash(error.message, "bad"); });
      });
      row.appendChild(remove);
      list.appendChild(row);
    });
  }

  function drawSuggestions() {
    var box = el("suggest");
    clear(box);
    var existing = state.channels.map(function (channel) { return channel.name.toLowerCase(); });
    var offered = state.suggestedChannels.filter(function (channel) {
      return existing.indexOf(channel.name.toLowerCase()) < 0;
    });
    el("suggest-label").hidden = offered.length === 0;
    offered.forEach(function (channel) {
      var button = text("button", "+ " + channel.name);
      button.type = "button";
      button.addEventListener("click", function () {
        api("PUT", "/api/channel", { name: channel.name })
          .then(function () { flash(channel.name + " added.", "ok"); return loadState(); })
          .catch(function (error) { flash(error.message, "bad"); });
      });
      box.appendChild(button);
    });
  }

  function drawFeedList() {
    var table = el("feedlist");
    var body = table.querySelector("tbody");
    clear(body);
    var any = state.feeds.length > 0;
    table.hidden = !any;
    el("feedlist-empty").hidden = any;
    state.feeds.forEach(function (feed) {
      var row = document.createElement("tr");
      row.appendChild(text("td", feed.channel));
      row.appendChild(text("td", feed.room));
      row.appendChild(text("td", feed.path, "mono wrap"));
      var cell = document.createElement("td");
      var remove = text("button", "Remove", "btn ghost");
      remove.type = "button";
      remove.addEventListener("click", function () {
        api("DELETE", "/api/feed?id=" + encodeURIComponent(feed.id))
          .then(function () { flash("That file is no longer registered.", "ok"); return loadState(); })
          .catch(function (error) { flash(error.message, "bad"); });
      });
      cell.appendChild(remove);
      row.appendChild(cell);
      body.appendChild(row);
    });
  }

  function drawLastScan() {
    var box = el("last-scan");
    if (!state.lastScan || !state.lastScan.at) { box.hidden = true; return; }
    var when = new Date(state.lastScan.at);
    var days = Math.floor((Date.now() - when.getTime()) / 86400000);
    var ago = days <= 0 ? "today" : plural(days, "day", "days") + " ago";
    box.textContent = "Last checked " + ago + ", on " + when.toLocaleString() +
      ". A check only sees the files as they were downloaded, so run it again after every export.";
    box.hidden = false;
  }

  /* ───────── the check ───────── */
  function runScan(pasted) {
    var body = { asOf: el("asof").value || "" };
    if (pasted && pasted.length) { body.pasted = pasted; }
    el("run-scan").disabled = true;
    flash("Reading the calendar files…");
    return api("POST", "/api/scan", body).then(function (data) {
      report = data;
      drawReport();
      flash(data.warning || "", data.warning ? "warn" : null);
      el("csv-link").href = "/api/stays.csv" + asOfParam();
      return loadState();
    }).catch(function (error) {
      flash(error.message, "bad");
    }).then(function () {
      el("run-scan").disabled = false;
    });
  }

  function drawReport() {
    var totals = report.totals;
    el("hl-nights").textContent = totals.doubleBookedNights;
    el("hl-verdict").textContent = report.verdict;
    // What already went wrong is shown separately rather than added in, so the
    // headline stays a number the owner can still act on.
    el("hl-past").textContent = totals.pastDoubleBookedNights
      ? "A further " + plural(totals.pastDoubleBookedNights, "night", "nights") +
        " before " + pretty(report.asOf) + " went double-booked and cannot be undone."
      : "";
    el("hl-past").hidden = !totals.pastDoubleBookedNights;
    el("hl-cross").textContent = totals.crossConflicts;
    el("hl-unwatched").textContent = totals.unwatched;
    el("hl-turn").textContent = totals.turnarounds;

    drawConflicts();
    drawTurnarounds();
    drawFeedStatus();
    drawIssues();
    drawUnwatched();
    drawRooms();
  }

  function drawConflicts() {
    var table = el("conflicts");
    var body = table.querySelector("tbody");
    clear(body);
    var rows = report.conflicts || [];
    table.hidden = rows.length === 0;
    el("conflicts-empty").hidden = rows.length > 0;
    el("conflicts-empty").textContent = report.totals.feedsRead === 0
      ? "Nothing could be read, so nothing could be compared."
      : "No night is sold twice in the files as they stand.";

    rows.forEach(function (conflict) {
      var row = document.createElement("tr");
      // The binary's own one-line summary, so a reader who cannot scan the
      // table across still gets the whole clash.
      if (conflict.text) { row.title = conflict.text; }
      row.appendChild(text("td", conflict.room + (conflict.past ? " (past)" : "")));
      row.appendChild(text("td", nightsLabel(conflict.nights), "mono"));
      row.appendChild(text("td", conflict.nights.from ? Math.max(0, daysBetween(conflict.nights)) : 0, "num"));

      var cell = document.createElement("td");
      cell.className = "wrap";
      [conflict.a, conflict.b].forEach(function (stay) {
        var line = document.createElement("span");
        line.className = "side";
        var who = text("b", stay.channel);
        line.appendChild(who);
        line.appendChild(document.createTextNode(
          " · " + pretty(stay.arrive) + " to " + pretty(stay.depart) +
          (stay.uid ? " · " + stay.uid : "") +
          " · " + stay.source.file + " line " + stay.source.line
        ));
        cell.appendChild(line);
      });
      if (!conflict.crossChannel) {
        cell.appendChild(text("span", "Both sides came from the same channel, which is more often a stale export than two real guests. Check it there before cancelling anything.", "side"));
      }
      row.appendChild(cell);
      body.appendChild(row);
    });
  }

  /* utcDay turns 2026-03-10 into an instant at UTC midnight. Plain calendar
     dates are read as UTC on purpose: parsing them in the browser's own zone
     would let a daylight-saving shift round a difference of nights to the
     wrong whole number. */
  function utcDay(iso) {
    var parts = String(iso || "").split("-");
    if (parts.length !== 3) { return NaN; }
    return Date.UTC(Number(parts[0]), Number(parts[1]) - 1, Number(parts[2]));
  }

  /* daysBetween counts the nights in a span the binary sent. */
  function daysBetween(span) {
    if (!span || !span.from || !span.to) { return 0; }
    var nights = Math.round((utcDay(span.to) - utcDay(span.from)) / 86400000);
    return isFinite(nights) ? nights : 0;
  }

  function drawTurnarounds() {
    var table = el("turnarounds");
    var body = table.querySelector("tbody");
    clear(body);
    var rows = report.turnarounds || [];
    table.hidden = rows.length === 0;
    el("turn-empty").hidden = rows.length > 0;
    rows.forEach(function (turn) {
      var row = document.createElement("tr");
      row.appendChild(text("td", pretty(turn.on), "mono"));
      row.appendChild(text("td", turn.room));
      row.appendChild(text("td", turn.out.channel + " · in since " + pretty(turn.out.arrive)));
      row.appendChild(text("td", turn.in.channel + " · until " + pretty(turn.in.depart)));
      body.appendChild(row);
    });
  }

  function drawFeedStatus() {
    var table = el("feedstatus");
    var body = table.querySelector("tbody");
    clear(body);
    var rows = report.feeds || [];
    table.hidden = rows.length === 0;
    el("feeds-empty").hidden = rows.length > 0;

    rows.forEach(function (feed) {
      var row = document.createElement("tr");
      row.appendChild(text("td", feed.channel));
      row.appendChild(text("td", feed.room));
      row.appendChild(text("td", feed.read ? feed.stays : "—", "num"));
      row.appendChild(text("td", feed.read ? feed.nights : "—", "num"));
      row.appendChild(text("td", feed.path, "mono wrap"));

      var cell = document.createElement("td");
      cell.className = "wrap";
      var level = "ok";
      var words = feed.dated
        ? (feed.ageDays === 0 ? "read, saved today" : "read, " + plural(feed.ageDays, "day", "days") + " old")
        : "read";
      if (!feed.read) { level = "bad"; words = "could not be read"; }
      else if (feed.stale) { level = "warn"; words = plural(feed.ageDays, "day", "days") + " old — download it again"; }
      else if (feed.serious > 0) { level = "warn"; words = words + ", " + plural(feed.serious, "line", "lines") + " unclear"; }
      cell.appendChild(text("span", words, "state " + level));
      if (feed.error) { cell.appendChild(text("span", feed.error, "side")); }
      row.appendChild(cell);
      body.appendChild(row);
    });
  }

  function drawIssues() {
    var list = el("issues");
    clear(list);
    var rows = report.issues || [];
    list.hidden = rows.length === 0;
    el("issues-empty").hidden = rows.length > 0;
    rows.slice(0, 200).forEach(function (issue) {
      var row = document.createElement("li");
      row.setAttribute("data-serious", issue.kind === "broken" || issue.kind === "feed" ? "true" : "false");
      var where = issue.file || "";
      if (issue.line) { where = where + " line " + issue.line; }
      if (where) { row.appendChild(text("span", where, "where")); }
      row.appendChild(document.createTextNode(issue.text));
      list.appendChild(row);
    });
    if (rows.length > 200) {
      list.appendChild(text("li", "and " + (rows.length - 200) + " more, left off to keep this readable"));
    }
  }

  function drawUnwatched() {
    var list = el("unwatched");
    clear(list);
    var rows = report.unwatched || [];
    list.hidden = rows.length === 0;
    el("unwatched-empty").hidden = rows.length > 0;
    rows.forEach(function (pair) {
      list.appendChild(text("li", pair.channel + " has no calendar file for " + pair.room +
        ", so anything sold there is invisible to this check."));
    });
  }

  /* ───────── rooms and the blocked-dates calendar ───────── */
  function drawRooms() {
    var box = el("rooms");
    clear(box);
    var rooms = report.rooms || [];
    el("rooms-empty").hidden = rooms.length > 0;

    rooms.forEach(function (room) {
      var card = document.createElement("div");
      card.className = "roomcard";
      card.appendChild(text("h3", room.room));

      var meta = document.createElement("p");
      meta.className = "meta";
      meta.appendChild(document.createTextNode(
        plural(room.stays.length, "booking", "bookings") + " from " +
        (room.channels.length ? room.channels.join(", ") : "no channel") + " · " +
        plural(room.nights, "night", "nights") + " blocked in the window · " +
        plural(room.feeds, "file", "files")
      ));
      if (room.oversold > 0) {
        meta.appendChild(document.createTextNode(" · "));
        meta.appendChild(text("b", plural(room.oversold, "night", "nights") + " sold twice"));
      }
      card.appendChild(meta);

      var bars = document.createElement("div");
      bars.className = "bars";
      var shown = 0;
      var shortGaps = (room.shortGaps || []).map(function (gap) { return gap.from + ".." + gap.to; });

      (room.blocks || []).forEach(function (block) {
        if (shown >= 12) { return; }
        shown++;
        var bar = document.createElement("div");
        bar.className = "bar blocked";
        bar.appendChild(text("span", nightsLabel(block.span), "when"));
        bar.appendChild(text("span", plural(daysBetween(block.span), "night", "nights"), "n"));
        bar.appendChild(text("span", "booked · " + (block.channels || []).join(", "), "by"));
        bars.appendChild(bar);
      });
      (room.gaps || []).forEach(function (gap) {
        if (shown >= 20) { return; }
        shown++;
        var isShort = shortGaps.indexOf(gap.from + ".." + gap.to) >= 0;
        var bar = document.createElement("div");
        bar.className = "bar free" + (isShort ? " short" : "");
        bar.appendChild(text("span", nightsLabel(gap), "when"));
        bar.appendChild(text("span", plural(daysBetween(gap), "night", "nights"), "n"));
        bar.appendChild(text("span", isShort ? "free · a short gap, hard to sell" : "free", "by"));
        bars.appendChild(bar);
      });
      if (!shown) { bars.appendChild(text("div", "Nothing in the window.", "more")); }
      card.appendChild(bars);

      var exportRow = document.createElement("div");
      exportRow.className = "exportrow";

      var field = document.createElement("div");
      field.className = "field";
      var label = text("label", "Blocked dates for");
      var selectID = "for-" + room.room.replace(/[^A-Za-z0-9]+/g, "-");
      label.setAttribute("for", selectID);
      field.appendChild(label);
      var select = document.createElement("select");
      select.id = selectID;
      var everything = document.createElement("option");
      everything.value = "";
      everything.textContent = "every channel (my own copy)";
      select.appendChild(everything);
      (state.channels || []).forEach(function (channel) {
        var option = document.createElement("option");
        option.value = channel.name;
        option.textContent = channel.name + " — leaving out its own bookings";
        select.appendChild(option);
      });
      field.appendChild(select);
      exportRow.appendChild(field);

      var download = text("a", "Download .ics", "btn primary");
      function retarget() {
        var query = "/api/blocked.ics?room=" + encodeURIComponent(room.room);
        if (select.value) { query += "&for=" + encodeURIComponent(select.value); }
        if (el("asof").value) { query += "&asOf=" + encodeURIComponent(el("asof").value); }
        download.href = query;
      }
      select.addEventListener("change", retarget);
      retarget();
      download.setAttribute("download", "");
      exportRow.appendChild(download);
      card.appendChild(exportRow);

      box.appendChild(card);
    });
  }

  /* ───────── actions ───────── */
  el("run-scan").addEventListener("click", function () { runScan(null); });
  el("asof").addEventListener("change", function () { el("csv-link").href = "/api/stays.csv" + asOfParam(); });

  el("add-room").addEventListener("click", function () {
    var name = el("room-name").value;
    api("PUT", "/api/room", { name: name, note: el("room-note").value })
      .then(function () {
        el("room-name").value = "";
        el("room-note").value = "";
        flash("Room added.", "ok");
        return loadState();
      })
      .catch(function (error) { flash(error.message, "bad"); });
  });

  el("add-channel").addEventListener("click", function () {
    api("PUT", "/api/channel", { name: el("channel-name").value, note: el("channel-note").value })
      .then(function () {
        el("channel-name").value = "";
        el("channel-note").value = "";
        flash("Channel added.", "ok");
        return loadState();
      })
      .catch(function (error) { flash(error.message, "bad"); });
  });

  el("add-feed").addEventListener("click", function () {
    api("PUT", "/api/feed", {
      channel: el("feed-channel").value,
      room: el("feed-room").value,
      path: el("feed-path").value
    }).then(function (result) {
      if (result.read) {
        flash("Registered. That file reads as " + plural(result.stays, "booking", "bookings") + ".", "ok");
        el("feed-path").value = "";
      } else {
        flash("Registered, but it could not be read yet: " + result.error, "warn");
      }
      return loadState();
    }).catch(function (error) { flash(error.message, "bad"); });
  });

  el("save-settings").addEventListener("click", function () {
    api("PUT", "/api/settings", {
      property: el("property").value,
      windowDays: parseInt(el("window-days").value, 10) || 0,
      staleDays: parseInt(el("stale-days").value, 10) || 0,
      shortGapNights: parseInt(el("short-gap").value, 10) || 0
    }).then(function () {
      flash("Settings saved.", "ok");
      return loadState();
    }).catch(function (error) { flash(error.message, "bad"); });
  });

  el("paste-file").addEventListener("change", function () {
    var file = el("paste-file").files && el("paste-file").files[0];
    if (!file) { return; }
    var reader = new FileReader();
    reader.onload = function () {
      el("paste-text").value = String(reader.result || "");
      flash("Read " + file.name + " into the box. Choose the channel and room, then check it.", "ok");
    };
    reader.onerror = function () { flash("That file could not be read in the browser.", "bad"); };
    reader.readAsText(file);
  });

  el("clear-pasted").addEventListener("click", function () {
    el("paste-text").value = "";
    el("paste-file").value = "";
    flash("");
  });

  el("check-pasted").addEventListener("click", function () {
    var body = el("paste-text").value;
    if (!body.trim()) { flash("Paste a calendar into the box first.", "warn"); return; }
    var file = el("paste-file").files && el("paste-file").files[0];
    runScan([{
      channel: el("paste-channel").value,
      room: el("paste-room").value,
      name: file ? file.name : "pasted calendar",
      text: body
    }]).then(function () { show("check"); });
  });

  /* ───────── start ───────── */
  var remembered = null;
  try { remembered = localStorage.getItem("ocsg-tab"); } catch (e) { remembered = null; }
  show(PANELS.indexOf(remembered) >= 0 ? remembered : "check");

  loadState().then(function () {
    if (state.feeds.length) { return runScan(null); }
    flash("Add your rooms and channels under Setup, then register one .ics file per channel per room.", "warn");
  }).catch(function (error) {
    flash("The tool could not be reached: " + error.message, "bad");
  });
}());
