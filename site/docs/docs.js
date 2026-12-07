"use strict";
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];

const articles = $$("article[data-slug]");
const scrim = $("#scrim");
const bySlug = Object.fromEntries(articles.map((a) => [a.dataset.slug, a]));
const slugify = (t) => t.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/(^-|-$)/g, "");

/* ── Heading ids and anchors ────────────────────── */
for (const a of articles) {
  for (const h of $$("h2, h3", a)) {
    h.id = `${a.dataset.slug}--${slugify(h.textContent)}`;
    const link = document.createElement("a");
    link.className = "anchor";
    link.href = `#/${a.dataset.slug}/${h.id.split("--")[1]}`;
    link.textContent = "#";
    link.setAttribute("aria-label", "Link to this section");
    h.append(link);
  }
}

/* ── Sidebar ────────────────────────────────────── */
const sidebar = $("#sidebar");
const groups = [];
for (const a of articles) {
  let g = groups.find((x) => x.name === a.dataset.group);
  if (!g) groups.push((g = { name: a.dataset.group, items: [] }));
  g.items.push(a);
}
const chevron = '<svg viewBox="0 0 24 24"><path d="M6 9l6 6 6-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';
sidebar.innerHTML = groups.map((g) => `
  <div class="side-group">
    <button type="button" aria-expanded="true">${g.name}${chevron}</button>
    <ul>${g.items.map((a) => `<li><a href="#/${a.dataset.slug}" data-slug="${a.dataset.slug}">${a.dataset.title}</a></li>`).join("")}</ul>
  </div>`).join("");
for (const g of $$(".side-group", sidebar)) {
  const ul = $("ul", g);
  ul.style.maxHeight = ul.scrollHeight + "px";
  $("button", g).addEventListener("click", (e) => {
    g.classList.toggle("closed");
    e.currentTarget.setAttribute("aria-expanded", !g.classList.contains("closed"));
  });
}

/* ── Code blocks: copy buttons ──────────────────── */
const copyIcon = '<svg viewBox="0 0 24 24"><g fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect x="8" y="8" width="13" height="13" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/></g></svg>';
for (const pre of $$("article pre")) {
  const b = document.createElement("button");
  b.className = "copy-code";
  b.innerHTML = copyIcon + "<span>Copy</span>";
  b.addEventListener("click", async () => {
    // drop prompts and trailing comments from shell snippets
    const code = $("code", pre).innerText;
    const isShell = /^\s*\$ /m.test(code);
    const text = isShell
      ? code.split("\n").filter((l) => l.trim()).map((l) => l.replace(/^\$ /, "").replace(/\s+# .*$/, "")).join("\n")
      : code;
    try { await navigator.clipboard.writeText(text.trim()); b.classList.add("done"); b.lastChild.textContent = "Copied"; }
    catch { b.lastChild.textContent = "Select it"; }
    setTimeout(() => { b.classList.remove("done"); b.lastChild.textContent = "Copy"; }, 1500);
  });
  pre.append(b);
}

/* ── Router ─────────────────────────────────────── */
const crumbs = $("#crumbs");
const pager = $("#pager");
const tocList = $("#toc-list");
let current = null;
let spy = null;

function parseHash() {
  const m = location.hash.match(/^#\/([^/]+)(?:\/(.+))?$/);
  if (!m || !bySlug[m[1]]) return { slug: "introduction", anchor: null };
  return { slug: m[1], anchor: m[2] || null };
}

function route() {
  const { slug, anchor } = parseHash();
  const a = bySlug[slug];
  if (current !== a) {
    articles.forEach((x) => x.classList.toggle("on", x === a));
    current = a;
    $$(".side-group a", sidebar).forEach((l) => l.classList.toggle("on", l.dataset.slug === slug));
    document.title = `${a.dataset.title} — Caravan docs`;
    crumbs.innerHTML = `<a href="#/introduction">Docs</a><span class="sep">›</span><span>${a.dataset.group}</span><span class="sep">›</span><span style="color:var(--text)">${a.dataset.title}</span>`;
    const i = articles.indexOf(a);
    const prev = articles[i - 1], next = articles[i + 1];
    pager.innerHTML =
      (prev ? `<a class="prev" href="#/${prev.dataset.slug}"><small>← Previous</small><b>${prev.dataset.title}</b></a>` : "") +
      (next ? `<a class="next" href="#/${next.dataset.slug}"><small>Next →</small><b>${next.dataset.title}</b></a>` : "");
    buildToc(a);
    closeMenu();
    if (!anchor) scrollTo({ top: 0 });
  }
  if (anchor) {
    const target = document.getElementById(`${slug}--${anchor}`);
    if (target) requestAnimationFrame(() => target.scrollIntoView({ behavior: "smooth", block: "start" }));
  }
}

function buildToc(a) {
  const heads = $$("h2, h3", a);
  tocList.innerHTML = heads.map((h) => `<li><a class="${h.tagName === "H3" ? "l3" : ""}" href="#/${a.dataset.slug}/${h.id.split("--")[1]}" data-id="${h.id}">${h.firstChild.textContent}</a></li>`).join("");
  $("#toc").style.visibility = heads.length ? "visible" : "hidden";
  if (spy) spy.disconnect();
  const links = $$("a", tocList);
  const visible = new Set();
  spy = new IntersectionObserver((entries) => {
    for (const e of entries) e.isIntersecting ? visible.add(e.target.id) : visible.delete(e.target.id);
    const firstVisible = heads.find((h) => visible.has(h.id));
    const id = firstVisible ? firstVisible.id : null;
    if (id) links.forEach((l) => l.classList.toggle("on", l.dataset.id === id));
  }, { rootMargin: "-70px 0px -65% 0px" });
  heads.forEach((h) => spy.observe(h));
  if (links[0]) links[0].classList.add("on");
}

addEventListener("hashchange", route);
route();

/* ── Theme ──────────────────────────────────────── */
$("#theme-btn").addEventListener("click", () => {
  const next = document.documentElement.dataset.theme === "dark" ? "light" : "dark";
  document.documentElement.dataset.theme = next;
  try { localStorage.setItem("caravan-docs-theme", next); } catch {}
});

/* ── Mobile menu ────────────────────────────────── */
function closeMenu() { sidebar.classList.remove("open"); scrim.classList.remove("on"); }
$("#menu-btn").addEventListener("click", () => { sidebar.classList.toggle("open"); scrim.classList.toggle("on"); });
scrim.addEventListener("click", closeMenu);

/* ── Copy page ──────────────────────────────────── */
$("#copy-page").addEventListener("click", async (e) => {
  const btn = e.currentTarget;
  const clone = current.cloneNode(true);
  $$(".copy-code, .anchor", clone).forEach((n) => n.remove());
  try { await navigator.clipboard.writeText(clone.innerText.trim()); btn.lastChild.textContent = "Copied"; }
  catch { btn.lastChild.textContent = "Could not copy"; }
  setTimeout(() => (btn.lastChild.textContent = "Copy page"), 1500);
});

/* ── Search ─────────────────────────────────────── */
const search = $("#search");
const input = $("#search-input");
const results = $("#results");
const index = [];
for (const a of articles) {
  const clean = (n) => { const c = n.cloneNode(true); $$(".copy-code, .anchor", c).forEach((x) => x.remove()); return c.innerText.replace(/\s+/g, " ").trim(); };
  index.push({ title: a.dataset.title, where: a.dataset.group, href: `#/${a.dataset.slug}`, text: clean(a) });
  for (const h of $$("h2, h3", a)) {
    // the text of a section: everything until the next heading
    let t = "", n = h.nextElementSibling;
    while (n && !/^H[23]$/.test(n.tagName)) { t += " " + clean(n); n = n.nextElementSibling; }
    index.push({ title: h.firstChild.textContent, where: `${a.dataset.title}`, href: `#/${a.dataset.slug}/${h.id.split("--")[1]}`, text: t.trim() });
  }
}
let sel = 0, hits = [];
const esc = (s) => s.replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" }[c]));
function render(q) {
  const terms = q.toLowerCase().split(/\s+/).filter(Boolean);
  if (!terms.length) {
    hits = index.filter((e) => !e.href.includes("/", 2)).slice(0, 8);
  } else {
    hits = index
      .map((e) => {
        const t = e.title.toLowerCase(), x = e.text.toLowerCase();
        let score = 0;
        for (const term of terms) {
          if (t.includes(term)) score += t.startsWith(term) ? 12 : 8;
          else if (x.includes(term)) score += 2;
          else return null;
        }
        return { ...e, score };
      })
      .filter(Boolean)
      .sort((a, b) => b.score - a.score)
      .slice(0, 12);
  }
  sel = 0;
  if (!hits.length) { results.innerHTML = `<li class="empty">No result for “${esc(q)}”</li>`; return; }
  const mark = (s) => { let out = esc(s); for (const term of terms) out = out.replace(new RegExp(`(${term.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")})`, "ig"), "<mark>$1</mark>"); return out; };
  results.innerHTML = hits.map((h, i) => {
    let snip = h.text;
    if (terms[0]) { const at = snip.toLowerCase().indexOf(terms[0]); if (at > 40) snip = "…" + snip.slice(at - 30); }
    return `<li class="${i === 0 ? "on" : ""}"><a href="${h.href}"><b>${mark(h.title)} <span style="font-weight:400">· ${esc(h.where)}</span></b><span>${mark(snip.slice(0, 140))}</span></a></li>`;
  }).join("");
}
function openSearch() { search.hidden = false; input.value = ""; render(""); input.focus(); }
function closeSearch() { search.hidden = true; }
$("#search-open").addEventListener("click", openSearch);
search.addEventListener("click", (e) => { if (e.target === search) closeSearch(); });
results.addEventListener("click", (e) => { if (e.target.closest("a")) closeSearch(); });
input.addEventListener("input", () => render(input.value));
input.addEventListener("keydown", (e) => {
  const items = $$("li:not(.empty)", results);
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    if (!items.length) return;
    sel = (sel + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
    items.forEach((li, i) => li.classList.toggle("on", i === sel));
    items[sel].scrollIntoView({ block: "nearest" });
  } else if (e.key === "Enter" && hits[sel]) {
    location.hash = hits[sel].href;
    closeSearch();
  }
});
addEventListener("keydown", (e) => {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") { e.preventDefault(); search.hidden ? openSearch() : closeSearch(); }
  else if (e.key === "/" && search.hidden && !/input|textarea/i.test(document.activeElement.tagName)) { e.preventDefault(); openSearch(); }
  else if (e.key === "Escape" && !search.hidden) closeSearch();
});
