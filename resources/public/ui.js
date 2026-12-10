// FastyGo UI script: small progressive enhancement over the server-rendered pages. Pages work without it.
(function () {
  "use strict";
  var csrf = function () {
    var m = document.querySelector('meta[name="csrf-token"]');
    return m ? m.content : "";
  };

  // Confirm destructive submits: <form data-confirm="…"> (text from the ui dictionary).
  document.addEventListener("submit", function (e) {
    var form = e.target;
    var msg = form.getAttribute("data-confirm");
    if (msg && !window.confirm(msg)) e.preventDefault();
  });

  // Bulk selection: <input type="checkbox" data-select-all="ids[]">
  document.addEventListener("change", function (e) {
    var name = e.target.getAttribute && e.target.getAttribute("data-select-all");
    if (!name) return;
    document.querySelectorAll('input[type="checkbox"][name="' + name + '"]').forEach(function (box) {
      box.checked = e.target.checked;
    });
  });

  // Slug autofill: <input data-slug-from="title">
  document.querySelectorAll("[data-slug-from]").forEach(function (slug) {
    var source = slug.form && slug.form.elements[slug.getAttribute("data-slug-from")];
    if (!source) return;
    var touched = slug.value !== "";
    slug.addEventListener("input", function () { touched = slug.value !== ""; });
    source.addEventListener("input", function () {
      if (touched) return;
      slug.value = source.value.toLowerCase().normalize("NFKD").replace(/[\u0300-\u036f]/g, "")
        .replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
    });
  });

  // Repeatable rows (content type field builder): <template data-repeat="fields"> + <button data-repeat-add="fields">
  document.addEventListener("click", function (e) {
    var add = e.target.closest && e.target.closest("[data-repeat-add]");
    if (add) {
      var key = add.getAttribute("data-repeat-add");
      var tpl = document.querySelector('template[data-repeat="' + key + '"]');
      var list = document.querySelector('[data-repeat-list="' + key + '"]');
      if (!tpl || !list) return;
      var index = list.children.length;
      while (list.querySelector('[data-index="' + index + '"]')) index++;
      // Clone the server-rendered row (no HTML strings) and put the index into its attributes.
      var row = tpl.content.cloneNode(true);
      row.querySelectorAll("*").forEach(function (el) {
        Array.prototype.forEach.call(el.attributes, function (attr) {
          if (attr.value.indexOf("__INDEX__") !== -1) el.setAttribute(attr.name, attr.value.replace(/__INDEX__/g, String(index)));
        });
      });
      list.appendChild(row);
      return;
    }
    var remove = e.target.closest && e.target.closest("[data-repeat-remove]");
    if (remove) {
      var row = remove.closest("[data-index]");
      if (row) row.remove();
    }
  });

  // Theme toggle: the UI8Kit ThemeToggle (`compose/theme-toggle.html`, data-ui8kit="theme-toggle").
  // theme.js already applied the saved or system theme as data-theme on <html>; here the
  // button flips it, saves the choice and mirrors it in aria-pressed (pressed = dark).
  var root = document.documentElement;
  function isDark() { return root.getAttribute("data-theme") === "dark"; }
  function syncToggles() {
    document.querySelectorAll('[data-ui8kit="theme-toggle"]').forEach(function (b) {
      b.setAttribute("aria-pressed", isDark() ? "true" : "false");
    });
  }
  syncToggles();
  document.addEventListener("click", function (e) {
    if (!e.target.closest || !e.target.closest('[data-ui8kit="theme-toggle"]')) return;
    var next = isDark() ? "light" : "dark";
    root.setAttribute("data-theme", next);
    root.classList.toggle("dark", next === "dark");
    try { localStorage.setItem("theme", next); } catch (_) {}
    syncToggles();
  });

  // Roving focus for a group of buttons (ARIA tabs and toolbars): arrows, Home and End.
  function roving(group, selector, onMove) {
    group.addEventListener("keydown", function (e) {
      var items = Array.prototype.slice.call(group.querySelectorAll(selector));
      var index = items.indexOf(document.activeElement);
      if (index < 0) return;
      var next = { ArrowRight: index + 1, ArrowLeft: index - 1, Home: 0, End: items.length - 1 }[e.key];
      if (next === undefined) return;
      e.preventDefault();
      next = (next + items.length) % items.length;
      items.forEach(function (item, i) { item.setAttribute("tabindex", i === next ? "0" : "-1"); });
      items[next].focus();
      if (onMove) onMove(items[next]);
    });
  }

  // Markdown editor: [data-md-editor] around a textarea (resources/views/admin/field.html).
  // Without this script it stays a plain textarea.
  document.querySelectorAll("[data-md-editor]").forEach(function (editor) {
    var area = editor.querySelector("textarea");
    var bar = editor.querySelector("[data-md-bar]");
    var write = editor.querySelector("[data-md-write]");
    var preview = editor.querySelector("[data-md-preview]");
    var tools = editor.querySelector("[data-md-tools]");
    var url = editor.getAttribute("data-preview-url");
    if (!area || !bar) return;
    bar.hidden = false;
    var writeTab = editor.querySelector('[data-md-tab="write"]');
    if (writeTab) {
      write.setAttribute("role", "tabpanel");
      write.setAttribute("aria-labelledby", writeTab.id);
    }

    function replace(start, end, text, selectFrom, selectTo) {
      area.focus();
      area.setSelectionRange(start, end);
      // execCommand keeps the browser's undo history; setRangeText is the fallback.
      var done = false;
      try { done = document.execCommand("insertText", false, text); } catch (_) {}
      if (!done) {
        area.setRangeText(text, start, end, "end");
        area.dispatchEvent(new Event("input", { bubbles: true }));
      }
      area.setSelectionRange(start + selectFrom, start + selectTo);
    }
    function wrap(before, after, placeholder) {
      var start = area.selectionStart, end = area.selectionEnd;
      var picked = area.value.slice(start, end) || placeholder;
      replace(start, end, before + picked + after, before.length, before.length + picked.length);
    }
    function prefixLines(prefix) {
      var value = area.value;
      var start = value.lastIndexOf("\n", area.selectionStart - 1) + 1;
      var end = value.indexOf("\n", area.selectionEnd);
      if (end < 0) end = value.length;
      var lines = value.slice(start, end).split("\n");
      var all = lines.every(function (line) { return line.indexOf(prefix) === 0; });
      var text = lines.map(function (line) {
        return all ? line.slice(prefix.length) : prefix + line;
      }).join("\n");
      // A caret stays a caret (at the line end); a selection keeps the changed lines selected.
      var caret = area.selectionStart === area.selectionEnd;
      replace(start, end, text, caret ? text.length : 0, text.length);
    }
    var commands = {
      bold: function () { wrap("**", "**", "bold text"); },
      italic: function () { wrap("_", "_", "italic text"); },
      heading: function () { prefixLines("## "); },
      list: function () { prefixLines("- "); },
      code: function () {
        var picked = area.value.slice(area.selectionStart, area.selectionEnd);
        if (picked.indexOf("\n") >= 0) wrap("```\n", "\n```", "");
        else wrap("`", "`", "code");
      },
      link: function () {
        var start = area.selectionStart, end = area.selectionEnd;
        var label = area.value.slice(start, end) || "link text";
        var text = "[" + label + "](https://)";
        replace(start, end, text, label.length + 3, text.length - 1);
      }
    };

    if (tools) {
      roving(tools, "[data-md-cmd]");
      tools.addEventListener("click", function (e) {
        var button = e.target.closest("[data-md-cmd]");
        if (button && commands[button.getAttribute("data-md-cmd")]) commands[button.getAttribute("data-md-cmd")]();
      });
    }
    area.addEventListener("keydown", function (e) {
      if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
      var key = { b: "bold", i: "italic", k: "link" }[e.key.toLowerCase()];
      if (!key) return;
      e.preventDefault();
      commands[key]();
    });

    var tabs = Array.prototype.slice.call(editor.querySelectorAll("[data-md-tab]"));
    // Status lines come from the server's ui dictionary (data-md-empty/-loading/-error), as text.
    function note(attr, cls) {
      var p = document.createElement("p");
      p.className = cls;
      p.textContent = preview.getAttribute(attr) || "";
      preview.replaceChildren(p);
    }
    function show(mode) {
      tabs.forEach(function (tab) {
        var on = tab.getAttribute("data-md-tab") === mode;
        tab.setAttribute("aria-selected", on ? "true" : "false");
        // The selected look follows aria-selected (classes of the kit's accent tokens).
        ["bg-accent", "text-foreground"].forEach(function (c) { tab.classList.toggle(c, on); });
        tab.classList.toggle("text-muted-foreground", !on);
        tab.setAttribute("tabindex", on ? "0" : "-1");
      });
      write.hidden = mode !== "write";
      if (tools) tools.hidden = mode !== "write";
      if (!preview) return;
      preview.hidden = mode !== "preview";
      if (mode !== "preview") return;
      if (!area.value.trim()) {
        note("data-md-empty", "text-muted-foreground");
        return;
      }
      preview.setAttribute("aria-busy", "true");
      note("data-md-loading", "text-muted-foreground");
      fetch(url, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json", "Accept": "application/json", "X-CSRF-TOKEN": csrf() },
        body: JSON.stringify({ markdown: area.value })
      }).then(function (res) {
        if (!res.ok) throw new Error(String(res.status));
        return res.json();
      }).then(function (data) {
        // The server renders and sanitizes the HTML (goldmark + bluemonday): the one innerHTML of
        // the starter, an exception pending contract confirmation (docs/ui8kit.md).
        if (data.html) preview.innerHTML = data.html; else note("data-md-empty", "text-muted-foreground");
      }).catch(function () {
        note("data-md-error", "text-destructive");
      }).then(function () { preview.removeAttribute("aria-busy"); });
    }
    if (tabs.length) {
      var tablist = editor.querySelector('[role="tablist"]');
      roving(tablist, "[data-md-tab]", function (tab) { show(tab.getAttribute("data-md-tab")); });
      tablist.addEventListener("click", function (e) {
        var tab = e.target.closest("[data-md-tab]");
        if (tab) show(tab.getAttribute("data-md-tab"));
      });
    }
  });

  // Kanban drag and drop: <div data-kanban data-move-url="/app/tasks/move">
  //   lists: [data-kanban-list][data-column="ID"], cards: [data-kanban-card][data-id="ID"] draggable.
  //   Keyboard: the [data-kanban-move] buttons on a card, or Alt+arrow keys while it has focus.
  document.querySelectorAll("[data-kanban]").forEach(function (board) {
    var url = board.getAttribute("data-move-url");
    var status = board.querySelector("[data-kanban-status]");
    var dragged = null;
    board.querySelectorAll("[data-kanban-move], [data-kanban-help]").forEach(function (el) { el.hidden = false; });

    function lists() { return Array.prototype.slice.call(board.querySelectorAll("[data-kanban-list]")); }
    function save(card) {
      var list = card.closest("[data-kanban-list]");
      var cards = Array.prototype.slice.call(list.querySelectorAll("[data-kanban-card]"));
      lists().forEach(function (l) {
        var count = l.parentElement.querySelector("[data-kanban-count]");
        if (count) count.textContent = l.querySelectorAll("[data-kanban-card]").length;
      });
      if (!url) return;
      fetch(url, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json", "Accept": "application/json", "X-CSRF-TOKEN": csrf() },
        body: JSON.stringify({
          task: card.getAttribute("data-id"),
          column: list.getAttribute("data-column"),
          position: cards.indexOf(card)
        })
      }).then(function (res) {
        if (!res.ok) window.location.reload();
      }).catch(function () { window.location.reload(); });
    }
    function moveBy(card, direction) {
      var list = card.closest("[data-kanban-list]");
      var all = lists();
      var column = all.indexOf(list);
      if (direction === "up" || direction === "down") {
        var sibling = direction === "up" ? card.previousElementSibling : card.nextElementSibling;
        if (!sibling) return;
        if (direction === "up") list.insertBefore(card, sibling); else list.insertBefore(sibling, card);
      } else {
        var target = all[column + (direction === "left" ? -1 : 1)];
        if (!target) return;
        target.appendChild(card);
      }
      var name = card.closest("[data-kanban-list]").getAttribute("data-column-name") || "";
      var position = Array.prototype.indexOf.call(card.parentElement.children, card) + 1;
      // The message comes from the ui dictionary: data-kanban-moved="Moved to %s, position %d."
      var moved = board.getAttribute("data-kanban-moved") || "";
      if (status) status.textContent = moved.replace("%s", name).replace("%d", String(position));
      save(card);
      var again = card.querySelector('[data-kanban-dir="' + direction + '"]');
      if (again && document.activeElement && card.contains(document.activeElement) &&
          document.activeElement.hasAttribute("data-kanban-dir")) again.focus();
    }
    board.addEventListener("click", function (e) {
      var button = e.target.closest("[data-kanban-dir]");
      if (!button) return;
      moveBy(button.closest("[data-kanban-card]"), button.getAttribute("data-kanban-dir"));
    });
    board.addEventListener("keydown", function (e) {
      if (!e.altKey || e.ctrlKey || e.metaKey) return;
      var direction = { ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down" }[e.key];
      var card = e.target.closest && e.target.closest("[data-kanban-card]");
      if (!direction || !card) return;
      e.preventDefault();
      var focused = document.activeElement;
      moveBy(card, direction);
      if (focused && card.contains(focused)) focused.focus();
    });

    board.addEventListener("dragstart", function (e) {
      var card = e.target.closest("[data-kanban-card]");
      if (!card) return;
      dragged = card;
      card.classList.add("is-dragging");
      e.dataTransfer.effectAllowed = "move";
      e.dataTransfer.setData("text/plain", card.getAttribute("data-id"));
    });
    board.addEventListener("dragend", function () {
      if (dragged) dragged.classList.remove("is-dragging");
      board.querySelectorAll(".is-over").forEach(function (el) { el.classList.remove("is-over"); });
      dragged = null;
    });
    board.addEventListener("dragover", function (e) {
      var list = e.target.closest("[data-kanban-list]");
      if (!list || !dragged) return;
      e.preventDefault();
      list.classList.add("is-over");
      var after = null;
      list.querySelectorAll("[data-kanban-card]:not(.is-dragging)").forEach(function (card) {
        var box = card.getBoundingClientRect();
        if (after === null && e.clientY < box.top + box.height / 2) after = card;
      });
      if (after) list.insertBefore(dragged, after); else list.appendChild(dragged);
    });
    board.addEventListener("dragleave", function (e) {
      var list = e.target.closest("[data-kanban-list]");
      if (list && !list.contains(e.relatedTarget)) list.classList.remove("is-over");
    });
    board.addEventListener("drop", function (e) {
      var list = e.target.closest("[data-kanban-list]");
      if (!list || !dragged) return;
      e.preventDefault();
      list.classList.remove("is-over");
      save(dragged);
    });
  });
})();
