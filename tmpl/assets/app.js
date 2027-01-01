/*
 * awesome-go.com client script.
 *
 * One file, no dependencies. It runs on every page and only wires up the
 * pieces whose DOM hooks exist: search (hero + modal), sorting/facets on the
 * home and category pages, and the compare selection and compare page.
 * All text reaches the DOM through textContent; hrefs are validated first.
 */
(function () {
  "use strict";

  var DATA_URL = "/api/packages.json";
  var STORAGE_KEY = "awesome-go:compare";
  var MAX_COMPARE = 4;
  var PAGE_SIZE = 48;
  var RESULT_LIMIT = 8;
  var DEBOUNCE_MS = 80;
  var TOAST_MS = 3200;
  var DASH = "—";
  var SLUG_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,199}$/;
  var STATUS_LABELS = {
    active: "Active",
    quiet: "Quiet",
    stale: "Stale",
    archived: "Archived",
  };
  var SORTERS = {
    stars: function (a, b) {
      return (b.stars || 0) - (a.stars || 0) || cmpTitle(a, b);
    },
    activity: function (a, b) {
      return (
        cmpDateDesc(a.last_push, b.last_push) ||
        (b.stars || 0) - (a.stars || 0) ||
        cmpTitle(a, b)
      );
    },
    name: function (a, b) {
      return cmpTitle(a, b);
    },
    new: function (a, b) {
      return cmpDateDesc(a.added_at, b.added_at) || cmpTitle(a, b);
    },
  };

  /* ------------------------------------------------------------------ */
  /* Pure helpers (no DOM): matching, ranking, sorting, filtering, parsing */
  /* ------------------------------------------------------------------ */

  function splitTerms(q) {
    return String(q || "")
      .toLowerCase()
      .split(/\s+/)
      .filter(Boolean);
  }

  // The lowercase search text of a package is built once; the list is
  // searched on every keystroke.
  var haystacks = new WeakMap();

  function haystack(p) {
    var h = haystacks.get(p);
    if (h === undefined) {
      h = [p.title, p.owner_repo, p.description, p.category, p.subcategory]
        .concat(Array.isArray(p.topics) ? p.topics : [])
        .join(" ")
        .toLowerCase();
      haystacks.set(p, h);
    }
    return h;
  }

  function matchesTerms(p, terms) {
    var h = haystack(p);
    for (var i = 0; i < terms.length; i++) {
      if (h.indexOf(terms[i]) < 0) return false;
    }
    return true;
  }

  function titleHasAll(p, terms) {
    var t = String(p.title || "").toLowerCase();
    for (var i = 0; i < terms.length; i++) {
      if (t.indexOf(terms[i]) < 0) return false;
    }
    return true;
  }

  // Title matches first, then stars. Decorating avoids recomputing the title
  // test inside the comparator.
  function rankPackages(list, terms) {
    return list
      .map(function (p) {
        return { p: p, t: titleHasAll(p, terms) ? 1 : 0 };
      })
      .sort(function (a, b) {
        return b.t - a.t || (b.p.stars || 0) - (a.p.stars || 0);
      })
      .map(function (d) {
        return d.p;
      });
  }

  function searchPackages(pkgs, q, limit, excludeSlugs) {
    var terms = splitTerms(q);
    if (!terms.length) return [];
    var found = pkgs.filter(function (p) {
      return (
        matchesTerms(p, terms) &&
        !(excludeSlugs && excludeSlugs.indexOf(p.slug) >= 0)
      );
    });
    return rankPackages(found, terms).slice(0, limit);
  }

  function cmpStr(a, b) {
    return a < b ? -1 : a > b ? 1 : 0;
  }

  function cmpTitle(a, b) {
    return cmpStr(
      String(a.title || "").toLowerCase(),
      String(b.title || "").toLowerCase(),
    );
  }

  // ISO dates compare as strings; empty dates always go last.
  function cmpDateDesc(a, b) {
    if (a === b) return 0;
    if (!a) return 1;
    if (!b) return -1;
    return a < b ? 1 : -1;
  }

  function sortRecords(list, key) {
    var fn = Object.prototype.hasOwnProperty.call(SORTERS, key)
      ? SORTERS[key]
      : SORTERS.stars;
    return list.slice().sort(fn);
  }

  // Date 12 months before `now` as YYYY-MM-DD, to compare against last_push.
  function activeCutoff(now) {
    var d = new Date(now);
    d.setUTCFullYear(d.getUTCFullYear() - 1);
    return d.toISOString().slice(0, 10);
  }

  function isArchived(r) {
    return r.archived === true || r.status === "archived";
  }

  function passesFilters(r, f, cutoff) {
    var archived = isArchived(r);
    if (f.hideArchived && archived) return false;
    if (f.active && (archived || !r.last_push || r.last_push < cutoff))
      return false;
    if (f.license && r.license !== f.license) return false;
    if (f.minStars && (r.stars || 0) < f.minStars) return false;
    return true;
  }

  function filterRecords(list, f, now) {
    var cutoff = activeCutoff(now === undefined ? Date.now() : now);
    return list.filter(function (r) {
      return passesFilters(r, f, cutoff);
    });
  }

  function sanitizeSlugs(arr) {
    var out = [];
    for (var i = 0; i < arr.length && out.length < MAX_COMPARE; i++) {
      var s = typeof arr[i] === "string" ? arr[i].trim() : "";
      if (SLUG_RE.test(s) && out.indexOf(s) < 0) out.push(s);
    }
    return out;
  }

  function parseIds(str) {
    return sanitizeSlugs(String(str || "").split(","));
  }

  function parseStored(raw) {
    try {
      var v = JSON.parse(raw);
      return Array.isArray(v) ? sanitizeSlugs(v) : [];
    } catch (e) {
      return [];
    }
  }

  function uniqueSorted(values) {
    var seen = Object.create(null);
    values.forEach(function (v) {
      if (v) seen[v] = true;
    });
    return Object.keys(seen).sort(function (a, b) {
      return cmpStr(a.toLowerCase(), b.toLowerCase()) || cmpStr(a, b);
    });
  }

  function trimZero(s) {
    return s.replace(/\.0$/, "");
  }

  function compact(n) {
    n = Number(n) || 0;
    if (n < 1000) return String(n);
    if (n < 999500) {
      var k = n / 1000;
      return trimZero(k < 100 ? k.toFixed(1) : String(Math.round(k))) + "k";
    }
    return trimZero((n / 1e6).toFixed(1)) + "M";
  }

  function formatNumber(n) {
    return (Number(n) || 0).toLocaleString("en-US");
  }

  // Only same-site absolute paths: "//host" and "/\host" would leave the site.
  function safePath(p) {
    return (
      typeof p === "string" &&
      /^\/(?![\/\\])/.test(p) &&
      !/[\u0000-\u001f\u007f\\\s]/.test(p)
    );
  }

  function safeRepoUrl(u) {
    return (
      typeof u === "string" && /^https:\/\/[^\s\u0000-\u001f\u007f]+$/.test(u)
    );
  }

  function statusKey(s) {
    return Object.prototype.hasOwnProperty.call(STATUS_LABELS, s)
      ? s
      : "unknown";
  }

  function statusLabel(s) {
    return STATUS_LABELS[statusKey(s)] || "Unknown";
  }

  function isDefaultState(st) {
    return (
      !st.q &&
      st.sort === "stars" &&
      !st.active &&
      !st.license &&
      !st.minStars &&
      !st.hideArchived
    );
  }

  // Keeps the server-rendered wording ("48 featured packages") out of the way:
  // a bare number stays a bare number, anything else gets a full phrase.
  function countLabel(n, original) {
    if (/^\s*[\d.,]+\s*$/.test(original || "")) return String(n);
    return n + (n === 1 ? " package" : " packages");
  }

  function idsHref(list) {
    return list.length >= 2 ? "/compare/?ids=" + list.join(",") : "/compare/";
  }

  function debounce(fn, ms) {
    var timer = null;
    return function () {
      var self = this;
      var args = arguments;
      clearTimeout(timer);
      timer = setTimeout(function () {
        fn.apply(self, args);
      }, ms);
    };
  }

  if (typeof module !== "undefined" && module.exports) {
    module.exports = {
      splitTerms: splitTerms,
      matchesTerms: matchesTerms,
      rankPackages: rankPackages,
      searchPackages: searchPackages,
      sortRecords: sortRecords,
      activeCutoff: activeCutoff,
      passesFilters: passesFilters,
      filterRecords: filterRecords,
      sanitizeSlugs: sanitizeSlugs,
      parseIds: parseIds,
      parseStored: parseStored,
      uniqueSorted: uniqueSorted,
      compact: compact,
      safePath: safePath,
      safeRepoUrl: safeRepoUrl,
      statusKey: statusKey,
      isDefaultState: isDefaultState,
      countLabel: countLabel,
      idsHref: idsHref,
      buildCard: function () {
        return buildCard.apply(null, arguments);
      },
      buildCompareTable: function () {
        return buildCompareTable.apply(null, arguments);
      },
    };
  }
  if (typeof window === "undefined" || typeof document === "undefined") return;

  /* ------------------------------------------------------------------ */
  /* DOM helpers                                                          */
  /* ------------------------------------------------------------------ */

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = text;
    return n;
  }

  function $(sel, root) {
    return (root || document).querySelector(sel);
  }

  function $$(sel, root) {
    return Array.prototype.slice.call((root || document).querySelectorAll(sel));
  }

  function clearNode(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function setChildren(node, children) {
    clearNode(node);
    var frag = document.createDocumentFragment();
    children.forEach(function (c) {
      frag.appendChild(c);
    });
    node.appendChild(frag);
  }

  function currentPage() {
    return (document.body && document.body.getAttribute("data-page")) || "";
  }

  function isTyping(t) {
    if (!t || !t.tagName) return false;
    var tag = t.tagName.toUpperCase();
    return (
      tag === "INPUT" ||
      tag === "TEXTAREA" ||
      tag === "SELECT" ||
      t.isContentEditable === true
    );
  }

  var toastEl = null;
  var toastTimer = null;

  function showToast(msg) {
    if (!toastEl) {
      toastEl = el("div", "toast");
      toastEl.setAttribute("role", "status");
    }
    toastEl.textContent = msg;
    if (!toastEl.parentNode) document.body.appendChild(toastEl);
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () {
      if (toastEl.parentNode) toastEl.parentNode.removeChild(toastEl);
    }, TOAST_MS);
  }

  /* ------------------------------------------------------------------ */
  /* Package data, loaded once and only when something needs it           */
  /* ------------------------------------------------------------------ */

  var packagesPromise = null;
  var packageBySlug = Object.create(null);
  var dataHooks = [];
  var packagesIndexed = false;

  function indexPackages(list) {
    packagesIndexed = true;
    list.forEach(function (p) {
      if (p && typeof p.slug === "string") packageBySlug[p.slug] = p;
    });
    dataHooks.forEach(function (fn) {
      fn(list);
    });
  }

  // Resolves to the package array, or null when the request failed. A failure
  // is not memoized so the next interaction can retry.
  function loadPackages() {
    if (packagesPromise) return packagesPromise;
    if (typeof fetch !== "function") return Promise.resolve(null);
    packagesPromise = fetch(DATA_URL, { credentials: "same-origin" })
      .then(function (res) {
        if (!res.ok) throw new Error("HTTP " + res.status);
        return res.json();
      })
      .then(function (data) {
        var list = Array.isArray(data)
          ? data.filter(function (p) {
              return p && typeof p === "object";
            })
          : [];
        indexPackages(list);
        return list;
      })
      .catch(function () {
        packagesPromise = null;
        return null;
      });
    return packagesPromise;
  }

  // Interactive callers: tell the user when the index could not be loaded.
  function loadOrToast() {
    return loadPackages().then(function (list) {
      if (!list)
        showToast("Could not load the package index. Please try again.");
      return list;
    });
  }

  /* ------------------------------------------------------------------ */
  /* Cards                                                                */
  /* ------------------------------------------------------------------ */

  function buildPill(cls, text) {
    return el("span", "pill " + cls, text);
  }

  function buildCardLink(p) {
    var a = el("a", "card-link");
    if (safePath(p.path)) a.setAttribute("href", p.path);
    var avatar = el(
      "span",
      "avatar",
      (
        String(p.title || "")
          .trim()
          .charAt(0) || "?"
      ).toUpperCase(),
    );
    avatar.setAttribute("aria-hidden", "true");
    var body = el("span", "card-body");
    body.appendChild(el("span", "card-title", p.title || ""));
    body.appendChild(el("span", "card-repo", p.owner_repo || ""));
    body.appendChild(el("span", "card-desc", p.description || ""));
    a.appendChild(avatar);
    a.appendChild(body);
    return a;
  }

  function buildPills(p) {
    var box = el("div", "pills");
    if (p.stars > 0)
      box.appendChild(buildPill("pill-stars", "★ " + compact(p.stars)));
    if (p.license) box.appendChild(buildPill("pill-license", p.license));
    var key = statusKey(p.status);
    box.appendChild(buildPill("pill-status pill-" + key, statusLabel(key)));
    return box;
  }

  function buildToggle(slug) {
    var label = el("label", "compare-toggle");
    var input = el("input");
    input.setAttribute("type", "checkbox");
    input.setAttribute("data-slug", slug);
    input.checked = selection.indexOf(slug) >= 0;
    label.appendChild(input);
    label.appendChild(document.createTextNode(" Compare"));
    return label;
  }

  function buildCard(p) {
    var li = el("li", "card");
    var attrs = {
      "data-slug": p.slug || "",
      "data-name": (
        String(p.title || "") +
        " " +
        String(p.owner_repo || "")
      ).toLowerCase(),
      "data-stars": String(p.stars || 0),
      "data-push": p.last_push || "",
      "data-added": p.added_at || "",
      "data-license": p.license || "",
      "data-status": statusKey(p.status),
      "data-archived": isArchived(p) ? "true" : "false",
    };
    Object.keys(attrs).forEach(function (k) {
      li.setAttribute(k, attrs[k]);
    });
    li.appendChild(buildCardLink(p));
    li.appendChild(buildPills(p));
    if (SLUG_RE.test(p.slug || "")) li.appendChild(buildToggle(p.slug));
    return li;
  }

  // Server-rendered cards carry everything needed as data-* attributes, so
  // category pages never fetch the JSON.
  function cardRecord(card) {
    var title = $(".card-title", card);
    return {
      el: card,
      title: title ? title.textContent : card.getAttribute("data-name") || "",
      stars: parseInt(card.getAttribute("data-stars"), 10) || 0,
      last_push: card.getAttribute("data-push") || "",
      added_at: card.getAttribute("data-added") || "",
      license: card.getAttribute("data-license") || "",
      status: card.getAttribute("data-status") || "",
      archived: card.getAttribute("data-archived") === "true",
    };
  }

  /* ------------------------------------------------------------------ */
  /* Facet controls shared by the home and category pages                 */
  /* ------------------------------------------------------------------ */

  function isPressed(node) {
    return !!node && node.getAttribute("aria-pressed") === "true";
  }

  function readControls() {
    var sortBtn = $('[data-sort][aria-pressed="true"]');
    var license = $('select[data-filter="license"]');
    var minStars = $('select[data-filter="min-stars"]');
    return {
      sort: sortBtn ? sortBtn.getAttribute("data-sort") : "stars",
      active: isPressed($('button[data-filter="active"]')),
      hideArchived: isPressed($('button[data-filter="hide-archived"]')),
      license: license ? license.value : "",
      minStars: minStars ? parseInt(minStars.value, 10) || 0 : 0,
    };
  }

  function bindControls(onChange) {
    $$("[data-sort]").forEach(function (btn) {
      btn.addEventListener("click", function () {
        $$("[data-sort]").forEach(function (b) {
          b.setAttribute("aria-pressed", b === btn ? "true" : "false");
        });
        onChange();
      });
    });
    $$(
      'button[data-filter="active"], button[data-filter="hide-archived"]',
    ).forEach(function (btn) {
      btn.addEventListener("click", function () {
        btn.setAttribute("aria-pressed", isPressed(btn) ? "false" : "true");
        onChange();
      });
    });
    $$(
      'select[data-filter="license"], select[data-filter="min-stars"]',
    ).forEach(function (sel) {
      sel.addEventListener("change", onChange);
    });
  }

  // Keeps the first "any license" option and appends the real licenses.
  function populateLicenses(licenses) {
    var select = $('select[data-filter="license"]');
    if (!select) return;
    var previous = select.value;
    while (select.options.length > 1) select.remove(select.options.length - 1);
    uniqueSorted(licenses).forEach(function (name) {
      var opt = el("option", "", name);
      opt.value = name;
      select.appendChild(opt);
    });
    select.value = previous;
  }

  function cardLicenses(cards) {
    return cards.map(function (c) {
      return c.getAttribute("data-license") || "";
    });
  }

  function cardsOf(grid) {
    return Array.prototype.filter.call(grid.children, function (c) {
      return c.classList && c.classList.contains("card");
    });
  }

  function setResultCount(n, original) {
    var node = $("#result-count");
    if (node) node.textContent = countLabel(n, original);
  }

  /* ------------------------------------------------------------------ */
  /* Category page: filter and sort the cards already in the page         */
  /* ------------------------------------------------------------------ */

  function initCategory() {
    var grid = $("#package-grid");
    if (!grid) return;
    var cards = cardsOf(grid);
    var records = cards.map(cardRecord);
    var countNode = $("#result-count");
    var originalCount = countNode ? countNode.textContent : "";
    var empty = $("#empty-state");
    populateLicenses(cardLicenses(cards));

    function apply() {
      var st = readControls();
      var keep = new Set(filterRecords(records, st));
      sortRecords(records, st.sort).forEach(function (r) {
        r.el.hidden = !keep.has(r);
        grid.appendChild(r.el);
      });
      setResultCount(keep.size, originalCount);
      if (empty) empty.hidden = keep.size > 0;
    }
    bindControls(apply);
    // The pressed sort tab is the default, so match the card order to it now.
    apply();
  }

  /* ------------------------------------------------------------------ */
  /* Home page: search, sort and facets over the full JSON list           */
  /* ------------------------------------------------------------------ */

  var home = null;

  function readHomeState() {
    var st = readControls();
    st.q = home.input ? home.input.value.trim() : "";
    return st;
  }

  function syncQueryParam(q) {
    try {
      var url = new URL(window.location.href);
      if (q) url.searchParams.set("q", q);
      else url.searchParams.delete("q");
      if (url.href !== window.location.href) {
        window.history.replaceState(
          null,
          "",
          url.pathname + url.search + url.hash,
        );
      }
    } catch (e) {
      /* URL sync is cosmetic. */
    }
  }

  function homeRestore() {
    home.token++;
    home.results = [];
    home.shown = 0;
    setChildren(home.grid, home.original);
    if (home.more) home.more.hidden = true;
    if (home.empty) home.empty.hidden = true;
    if (home.count) home.count.textContent = home.countText;
    syncCheckboxes();
  }

  function homeAppendMore() {
    var next = home.results.slice(home.shown, home.shown + PAGE_SIZE);
    var frag = document.createDocumentFragment();
    next.forEach(function (p) {
      frag.appendChild(buildCard(p));
    });
    home.grid.appendChild(frag);
    home.shown += next.length;
    if (home.more) home.more.hidden = home.shown >= home.results.length;
  }

  function homeResults(pkgs, st) {
    var terms = splitTerms(st.q);
    var list = terms.length
      ? pkgs.filter(function (p) {
          return matchesTerms(p, terms);
        })
      : pkgs;
    list = filterRecords(list, st);
    // With a query and the default sort, relevance wins; an explicit sort overrides it.
    return terms.length && st.sort === "stars"
      ? rankPackages(list, terms)
      : sortRecords(list, st.sort);
  }

  function homeRender(pkgs, st) {
    home.results = homeResults(pkgs, st);
    home.shown = 0;
    clearNode(home.grid);
    homeAppendMore();
    if (home.count)
      home.count.textContent = countLabel(home.results.length, home.countText);
    if (home.empty) home.empty.hidden = home.results.length > 0;
  }

  function homeApply() {
    var st = readHomeState();
    syncQueryParam(st.q);
    if (isDefaultState(st)) {
      homeRestore();
      return;
    }
    var token = ++home.token;
    loadOrToast().then(function (pkgs) {
      // A newer change (or a reset) supersedes this response.
      if (pkgs && token === home.token) homeRender(pkgs, readHomeState());
    });
  }

  function initHome() {
    var grid = $("#package-grid");
    if (!grid) return;
    var count = $("#result-count");
    home = {
      grid: grid,
      input: $("#search-input"),
      more: $("#show-more"),
      empty: $("#empty-state"),
      count: count,
      countText: count ? count.textContent : "",
      original: Array.prototype.slice.call(grid.children),
      results: [],
      shown: 0,
      token: 0,
    };
    populateLicenses(cardLicenses(cardsOf(grid)));
    dataHooks.push(function (list) {
      populateLicenses(
        list.map(function (p) {
          return p.license;
        }),
      );
    });
    bindControls(homeApply);
    bindHomeExtras();
    var q = new URLSearchParams(window.location.search).get("q");
    if (q && home.input) {
      home.input.value = q;
      homeApply();
    }
  }

  function bindHomeExtras() {
    var license = $('select[data-filter="license"]');
    if (license) {
      // Fetch the full license list as soon as the user reaches for it.
      var preload = function () {
        loadPackages();
      };
      license.addEventListener("pointerenter", preload, { once: true });
      license.addEventListener("focus", preload, { once: true });
    }
    if (home.more) home.more.addEventListener("click", homeAppendMore);
    if (home.input)
      home.input.addEventListener("input", debounce(homeApply, DEBOUNCE_MS));
    var form = $("#hero-search");
    if (form) {
      form.addEventListener("submit", function (e) {
        e.preventDefault();
        homeApply();
      });
    }
  }

  /* ------------------------------------------------------------------ */
  /* Search modal                                                         */
  /* ------------------------------------------------------------------ */

  var modal = null;

  function modalIsOpen() {
    return !!modal && !modal.root.hidden;
  }

  function modalAnchors() {
    return $$("a.modal-result", modal.list);
  }

  function modalSetActive(index) {
    var anchors = modalAnchors();
    modal.active = anchors.length
      ? (index + anchors.length) % anchors.length
      : -1;
    anchors.forEach(function (a, i) {
      var on = i === modal.active;
      a.classList.toggle("is-active", on);
      if (a.parentNode)
        a.parentNode.setAttribute("aria-selected", on ? "true" : "false");
      if (on && a.scrollIntoView) a.scrollIntoView({ block: "nearest" });
    });
  }

  function buildModalResult(p) {
    var li = el("li");
    li.setAttribute("role", "option");
    var a = el("a", "modal-result");
    a.setAttribute("href", p.path);
    a.appendChild(el("span", "modal-result-title", p.title || ""));
    var meta = [
      p.owner_repo,
      p.category,
      p.stars > 0 ? "★ " + compact(p.stars) : "",
    ];
    a.appendChild(
      el("span", "modal-result-meta", meta.filter(Boolean).join(" · ")),
    );
    li.appendChild(a);
    return li;
  }

  function modalMessage(text) {
    var li = el("li", "", text);
    li.setAttribute("role", "presentation");
    return li;
  }

  function modalRender(pkgs) {
    var q = modal.input.value;
    var items = [];
    if (!pkgs) {
      items.push(modalMessage("Search is unavailable right now."));
    } else if (splitTerms(q).length) {
      items = searchPackages(pkgs, q, RESULT_LIMIT)
        .filter(function (p) {
          return safePath(p.path);
        })
        .map(buildModalResult);
      if (!items.length) items.push(modalMessage("No packages found."));
    }
    setChildren(modal.list, items);
    modalSetActive(0);
  }

  function modalSearch() {
    var token = ++modal.token;
    if (!splitTerms(modal.input.value).length) {
      modalRender([]);
      return;
    }
    loadPackages().then(function (pkgs) {
      if (token === modal.token) modalRender(pkgs);
    });
  }

  function modalOpen() {
    if (!modal) buildModal();
    if (modalIsOpen()) return;
    modal.lastFocus = document.activeElement;
    modal.root.hidden = false;
    modal.input.focus();
    modal.input.select();
    modalSearch();
  }

  function modalClose() {
    if (!modalIsOpen()) return;
    modal.root.hidden = true;
    modal.token++;
    if (modal.lastFocus && modal.lastFocus.focus) modal.lastFocus.focus();
  }

  function modalKey(e) {
    var key = e.key;
    if (key === "Escape") {
      e.preventDefault();
      modalClose();
    } else if (key === "ArrowDown" || key === "ArrowUp") {
      e.preventDefault();
      modalSetActive(modal.active + (key === "ArrowDown" ? 1 : -1));
    } else if (key === "Enter") {
      var a = modalAnchors()[modal.active];
      if (a) {
        e.preventDefault();
        a.click();
      }
    } else if (key === "Tab") {
      // The dialog has a single tab stop; arrows move through the results.
      e.preventDefault();
      modal.input.focus();
    }
  }

  function buildModal() {
    var root = el("div", "modal");
    root.id = "search-modal";
    root.setAttribute("role", "dialog");
    root.setAttribute("aria-modal", "true");
    root.setAttribute("aria-label", "Search packages");
    root.hidden = true;
    var backdrop = el("div", "modal-backdrop");
    backdrop.setAttribute("data-close", "");
    var panel = el("div", "modal-panel");
    var input = el("input", "modal-input");
    input.id = "search-modal-input";
    input.setAttribute("type", "search");
    input.setAttribute("placeholder", "Search packages...");
    input.setAttribute("autocomplete", "off");
    input.setAttribute("aria-label", "Search packages");
    var list = el("ul", "modal-results");
    list.setAttribute("role", "listbox");
    panel.appendChild(input);
    panel.appendChild(list);
    root.appendChild(backdrop);
    root.appendChild(panel);
    document.body.appendChild(root);
    modal = {
      root: root,
      input: input,
      list: list,
      active: -1,
      token: 0,
      lastFocus: null,
    };
    input.addEventListener("input", debounce(modalSearch, DEBOUNCE_MS));
    root.addEventListener("click", function (e) {
      if (e.target.closest && e.target.closest("[data-close]")) modalClose();
    });
    list.addEventListener("mouseover", function (e) {
      var a = e.target.closest ? e.target.closest("a.modal-result") : null;
      if (a) modalSetActive(modalAnchors().indexOf(a));
    });
  }

  function focusSearch() {
    var hero = currentPage() === "home" ? $("#search-input") : null;
    if (!hero) {
      modalOpen();
      return;
    }
    hero.focus();
    hero.select();
  }

  function isModifier(e) {
    return e.metaKey || e.ctrlKey || e.altKey;
  }

  function onKeydown(e) {
    if (e.isComposing || e.defaultPrevented || typeof e.key !== "string") return;
    if (
      (e.metaKey || e.ctrlKey) &&
      !e.altKey &&
      !e.shiftKey &&
      e.key.toLowerCase() === "k"
    ) {
      e.preventDefault();
      if (modalIsOpen()) modalClose();
      else modalOpen();
    } else if (modalIsOpen()) {
      modalKey(e);
    } else if (e.key === "/" && !isModifier(e) && !isTyping(e.target)) {
      e.preventDefault();
      focusSearch();
    }
  }

  function initSearchUi() {
    var trigger = $("#search-trigger");
    if (trigger) trigger.addEventListener("click", modalOpen);
    document.addEventListener("keydown", onKeydown);
  }

  /* ------------------------------------------------------------------ */
  /* Compare selection                                                    */
  /* ------------------------------------------------------------------ */

  var selection = [];
  var selectionListeners = [];
  var urlMode = false;
  var titlesRequested = false;

  function readStored() {
    try {
      return parseStored(window.localStorage.getItem(STORAGE_KEY));
    } catch (e) {
      return [];
    }
  }

  function writeStored(list) {
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(list));
    } catch (e) {
      /* Private mode or quota: the selection simply will not persist. */
    }
  }

  function writeIdsParam(list) {
    try {
      var path =
        window.location.pathname +
        (list.length ? "?ids=" + list.join(",") : "");
      window.history.replaceState(null, "", path + window.location.hash);
    } catch (e) {
      /* URL sync is cosmetic. */
    }
  }

  function titleOf(slug) {
    var node = $('.card[data-slug="' + slug + '"] .card-title');
    if (node) return node.textContent;
    return packageBySlug[slug] ? packageBySlug[slug].title : null;
  }

  function syncCheckboxes() {
    $$(".compare-toggle input[data-slug]").forEach(function (cb) {
      cb.checked = selection.indexOf(cb.getAttribute("data-slug")) >= 0;
    });
  }

  function syncAddButtons() {
    $$("[data-compare-add]").forEach(function (btn) {
      var on = selection.indexOf(btn.getAttribute("data-compare-add")) >= 0;
      btn.setAttribute("aria-pressed", on ? "true" : "false");
      btn.textContent = on ? "Remove from Compare" : "Add to Compare";
    });
  }

  function widgetItem(slug) {
    var li = el("li");
    li.appendChild(el("span", "", titleOf(slug) || slug));
    var btn = el("button", "", "×");
    btn.setAttribute("type", "button");
    btn.setAttribute("data-compare-remove", slug);
    btn.setAttribute("aria-label", "Remove");
    li.appendChild(btn);
    return li;
  }

  // Titles normally come from cards in the page; the JSON is only fetched
  // when a selected package has no card here (e.g. on a project page).
  function ensureTitles() {
    // Once indexed, a still-missing title is an unknown slug: do not loop.
    if (titlesRequested || packagesIndexed) return;
    titlesRequested = true;
    loadPackages().then(function (list) {
      titlesRequested = false;
      if (list) renderWidget();
    });
  }

  function renderWidget() {
    var widget = $("#compare-widget");
    if (!widget) return;
    var list = $("[data-compare-list]", widget);
    var empty = $("[data-compare-empty]", widget);
    if (list) setChildren(list, selection.map(widgetItem));
    if (empty) empty.hidden = selection.length > 0;
    if (
      selection.some(function (s) {
        return !titleOf(s);
      })
    )
      ensureTitles();
  }

  function syncBar() {
    var bar = $("#compare-bar");
    if (!bar) return;
    bar.hidden = selection.length === 0;
    $$("[data-compare-count]", bar).forEach(function (n) {
      n.textContent = String(selection.length);
    });
  }

  function syncOpenLinks() {
    var href = idsHref(selection);
    $$("[data-compare-open]").forEach(function (a) {
      a.setAttribute("href", href);
    });
  }

  function syncCompareUI() {
    syncCheckboxes();
    syncAddButtons();
    renderWidget();
    syncBar();
    syncOpenLinks();
  }

  function commitSelection(list) {
    selection = list;
    writeStored(list);
    if (currentPage() === "compare") {
      urlMode = list.length > 0;
      writeIdsParam(list);
    }
    syncCompareUI();
    selectionListeners.forEach(function (fn) {
      fn();
    });
  }

  // Returns false when the package was refused because 4 are already selected.
  function addSlug(slug) {
    if (!SLUG_RE.test(slug || "")) return false;
    if (selection.indexOf(slug) >= 0) return true;
    if (selection.length >= MAX_COMPARE) {
      showToast(
        "You can compare up to " + MAX_COMPARE + " packages. Remove one first.",
      );
      return false;
    }
    commitSelection(selection.concat([slug]));
    return true;
  }

  function removeSlug(slug) {
    if (selection.indexOf(slug) < 0) return;
    commitSelection(
      selection.filter(function (s) {
        return s !== slug;
      }),
    );
  }

  function toggleSlug(slug) {
    if (selection.indexOf(slug) >= 0) removeSlug(slug);
    else addSlug(slug);
  }

  function onCompareClick(e) {
    var t = e.target;
    if (!t || !t.closest) return;
    var add = t.closest("[data-compare-add]");
    if (add) {
      toggleSlug(add.getAttribute("data-compare-add"));
      return;
    }
    var rm = t.closest("[data-compare-remove]");
    if (rm) removeSlug(rm.getAttribute("data-compare-remove"));
  }

  function onCompareChange(e) {
    var cb = e.target;
    if (!cb || !cb.matches || !cb.matches(".compare-toggle input[data-slug]"))
      return;
    var slug = cb.getAttribute("data-slug");
    if (cb.checked) addSlug(slug);
    else removeSlug(slug);
    // A refused fifth package must not stay ticked.
    cb.checked = selection.indexOf(slug) >= 0;
  }

  function onStorage(e) {
    if (e.key !== null && e.key !== STORAGE_KEY) return;
    // A shared ?ids= link keeps priority over other tabs' selections.
    if (currentPage() === "compare" && urlMode) return;
    selection = readStored();
    syncCompareUI();
    selectionListeners.forEach(function (fn) {
      fn();
    });
  }

  function initSelection() {
    var ids = new URLSearchParams(window.location.search).get("ids");
    if (currentPage() === "compare" && ids !== null) {
      urlMode = true;
      selection = parseIds(ids);
    } else {
      selection = readStored();
    }
    document.addEventListener("click", onCompareClick);
    document.addEventListener("change", onCompareChange);
    window.addEventListener("storage", onStorage);
  }

  /* ------------------------------------------------------------------ */
  /* Compare page                                                         */
  /* ------------------------------------------------------------------ */

  function compareCell(content) {
    var td = el("td");
    if (content && content.nodeType) td.appendChild(content);
    else td.textContent = content;
    return td;
  }

  function maintenancePill(p) {
    var key = statusKey(p.status);
    return el("span", "pill pill-status pill-" + key, statusLabel(key));
  }

  function categoryText(p) {
    if (!p.category) return DASH;
    return p.subcategory ? p.category + " / " + p.subcategory : p.category;
  }

  function repositoryLink(p) {
    if (!safeRepoUrl(p.repo_url)) return p.owner_repo || DASH;
    var a = el("a", "", p.owner_repo || p.repo_url);
    a.setAttribute("href", p.repo_url);
    a.setAttribute("rel", "noopener nofollow");
    return a;
  }

  var COMPARE_ROWS = [
    [
      "Stars",
      function (p) {
        return formatNumber(p.stars);
      },
    ],
    [
      "Forks",
      function (p) {
        return formatNumber(p.forks);
      },
    ],
    [
      "License",
      function (p) {
        return p.license || DASH;
      },
    ],
    [
      "Last push",
      function (p) {
        return p.last_push || DASH;
      },
    ],
    [
      "Open issues",
      function (p) {
        return formatNumber(p.open_issues);
      },
    ],
    ["Maintenance", maintenancePill],
    [
      "Topics",
      function (p) {
        return (Array.isArray(p.topics) && p.topics.join(", ")) || DASH;
      },
    ],
    ["Category", categoryText],
    ["Repository", repositoryLink],
  ];

  function compareHeadCell(p) {
    var th = el("th");
    th.setAttribute("scope", "col");
    var title = el("a", "", p.title || p.slug);
    if (safePath(p.path)) title.setAttribute("href", p.path);
    th.appendChild(title);
    th.appendChild(el("span", "card-repo", p.owner_repo || ""));
    var rm = el("button", "compare-remove", "×");
    rm.setAttribute("type", "button");
    rm.setAttribute("data-compare-remove", p.slug);
    rm.setAttribute("aria-label", "Remove " + (p.title || p.slug));
    th.appendChild(rm);
    return th;
  }

  function buildCompareTable(list) {
    var table = el("table", "compare-table");
    var head = el("tr");
    var corner = el("th", "", "Package");
    corner.setAttribute("scope", "col");
    head.appendChild(corner);
    list.forEach(function (p) {
      head.appendChild(compareHeadCell(p));
    });
    table.appendChild(el("thead")).appendChild(head);
    var body = el("tbody");
    COMPARE_ROWS.forEach(function (row) {
      var tr = el("tr");
      var th = el("th", "", row[0]);
      th.setAttribute("scope", "row");
      tr.appendChild(th);
      list.forEach(function (p) {
        tr.appendChild(compareCell(row[1](p)));
      });
      body.appendChild(tr);
    });
    table.appendChild(body);
    return table;
  }

  function compareMessage(n) {
    if (n === 0)
      return "No packages selected yet. Search below to add 2 to 4 packages.";
    return (
      "Add at least one more package to compare (up to " + MAX_COMPARE + ")."
    );
  }

  var compareToken = 0;

  function drawCompare(host, found) {
    var nodes = [];
    if (found.length < 2)
      nodes.push(el("p", "compare-empty", compareMessage(found.length)));
    if (found.length) nodes.push(buildCompareTable(found));
    setChildren(host, nodes);
  }

  function renderCompare() {
    var host = $("#compare-table");
    if (!host) return;
    var token = ++compareToken;
    if (!selection.length) {
      drawCompare(host, []);
      return;
    }
    loadOrToast().then(function (pkgs) {
      if (token !== compareToken) return;
      if (!pkgs) {
        setChildren(host, [
          el("p", "compare-empty", "The package index could not be loaded."),
        ]);
        return;
      }
      var found = selection
        .map(function (s) {
          return packageBySlug[s];
        })
        .filter(Boolean);
      pruneUnknown(found);
      drawCompare(host, found);
    });
  }

  // Slugs that no longer exist (old shared links) would otherwise inflate the
  // count shown in the bar.
  function pruneUnknown(found) {
    if (found.length === selection.length) return;
    selection = found.map(function (p) {
      return p.slug;
    });
    if (!urlMode) writeStored(selection);
    else writeIdsParam(selection);
    syncCompareUI();
  }

  function pickerItem(p, onPick) {
    var li = el("li");
    var btn = el("button");
    btn.setAttribute("type", "button");
    btn.appendChild(el("strong", "", p.title || p.slug));
    btn.appendChild(document.createTextNode(" "));
    btn.appendChild(el("span", "", p.owner_repo || ""));
    btn.addEventListener("click", function () {
      onPick(p);
    });
    li.appendChild(btn);
    return li;
  }

  function initPicker() {
    var input = $("#compare-search");
    var results = $("#compare-results");
    if (!input || !results) return;
    var token = 0;

    function pick(p) {
      if (addSlug(p.slug)) {
        input.value = "";
        clearNode(results);
        input.focus();
      }
    }

    function run() {
      var mine = ++token;
      if (!splitTerms(input.value).length) {
        clearNode(results);
        return;
      }
      loadOrToast().then(function (pkgs) {
        if (!pkgs || mine !== token) return;
        var hits = searchPackages(pkgs, input.value, RESULT_LIMIT, selection);
        setChildren(
          results,
          hits.map(function (p) {
            return pickerItem(p, pick);
          }),
        );
      });
    }
    input.addEventListener("input", debounce(run, DEBOUNCE_MS));
  }

  function initComparePage() {
    selectionListeners.push(renderCompare);
    initPicker();
    renderCompare();
  }

  /* ------------------------------------------------------------------ */
  /* AI page: copy buttons                                                */
  /* ------------------------------------------------------------------ */

  function copyWithFallback(text) {
    var ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    var ok = false;
    try {
      ok = document.execCommand("copy");
    } catch (e) {
      ok = false;
    }
    document.body.removeChild(ta);
    return ok ? Promise.resolve() : Promise.reject(new Error("copy failed"));
  }

  function copyText(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(text).catch(function () {
        return copyWithFallback(text);
      });
    }
    return copyWithFallback(text);
  }

  function initCopyButtons() {
    var status = document.getElementById("copy-status");
    document.querySelectorAll("[data-copy-target]").forEach(function (btn) {
      var label = btn.textContent;
      var timer = null;
      function flash(msg) {
        btn.textContent = msg;
        if (status) status.textContent = msg;
        clearTimeout(timer);
        timer = setTimeout(function () {
          btn.textContent = label;
          if (status) status.textContent = "";
        }, 1500);
      }
      btn.addEventListener("click", function () {
        var src = document.getElementById(btn.getAttribute("data-copy-target"));
        if (!src) return;
        copyText(src.textContent).then(
          function () {
            flash("Copied");
          },
          function () {
            flash("Press Ctrl+C");
          }
        );
      });
    });
  }

  /* ------------------------------------------------------------------ */
  /* Boot                                                                 */
  /* ------------------------------------------------------------------ */

  function init() {
    var page = currentPage();
    initSelection();
    initSearchUi();
    if (page === "home") initHome();
    else if (page === "category") initCategory();
    else if (page === "compare") initComparePage();
    else if (page === "ai") initCopyButtons();
    syncCompareUI();
  }

  if (document.readyState === "loading")
    document.addEventListener("DOMContentLoaded", init);
  else init();
})();
