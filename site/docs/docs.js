"use strict";
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];

const article = $("article");
const scrim = $("#scrim");
const sidebar = $("#sidebar");

/* ── Old links: the docs used to be one page, at /docs/#/<page>/<section> ── */
const old = location.hash.match(/^#\/([a-z-]+)(?:\/(.+))?$/);
if (old) {
  const page = old[1] === "introduction" ? "/docs/" : `/docs/${old[1]}/`;
  if ($(`.side-group a[href="${page}"]`)) location.replace(page + (old[2] ? `#${old[2]}` : ""));
}

/* ── Sidebar ────────────────────────────────────── */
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
for (const pre of $$("pre", article)) {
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

/* ── Table of contents: follow the scroll ───────── */
const heads = $$("h2, h3", article);
const tocLinks = $$("#toc-list a");
const visible = new Set();
const spy = new IntersectionObserver((entries) => {
  for (const e of entries) e.isIntersecting ? visible.add(e.target.id) : visible.delete(e.target.id);
  const first = heads.find((h) => visible.has(h.id));
  if (first) tocLinks.forEach((l) => l.classList.toggle("on", l.hash === `#${first.id}`));
}, { rootMargin: "-70px 0px -65% 0px" });
heads.forEach((h) => spy.observe(h));
if (tocLinks[0]) tocLinks[0].classList.add("on");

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
  const clone = article.cloneNode(true);
  $$(".copy-code, .anchor", clone).forEach((n) => n.remove());
  try { await navigator.clipboard.writeText(clone.innerText.trim()); btn.lastChild.textContent = "Copied"; }
  catch { btn.lastChild.textContent = "Could not copy"; }
  setTimeout(() => (btn.lastChild.textContent = "Copy page"), 1500);
});

/* ── Search ─────────────────────────────────────── */
const search = $("#search");
const input = $("#search-input");
const results = $("#results");
let index = [];
let loading = null;
// Written by build.mjs; fetched the first time the search opens.
const loadIndex = () => (loading ??= fetch("/docs/search.json")
  .then((r) => { if (!r.ok) throw new Error(r.status); return r.json(); })
  .then((entries) => { index = entries; render(input.value); })
  .catch(() => { loading = null; results.innerHTML = '<li class="empty">The search could not load. Check your connection and try again.</li>'; }));
let sel = 0, hits = [];
const esc = (s) => s.replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" }[c]));
function render(q) {
  const terms = q.toLowerCase().split(/\s+/).filter(Boolean);
  if (!terms.length) {
    hits = index.filter((e) => !e.href.includes("#")).slice(0, 8);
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
function openSearch() { search.hidden = false; input.value = ""; if (index.length) render(""); else { results.innerHTML = ""; loadIndex(); } input.focus(); }
function closeSearch() { search.hidden = true; }
$("#search-open").addEventListener("click", openSearch);
search.addEventListener("click", (e) => { if (e.target === search) closeSearch(); });
results.addEventListener("click", (e) => { if (e.target.closest("a")) closeSearch(); });
input.addEventListener("input", () => { if (index.length) render(input.value); });
input.addEventListener("keydown", (e) => {
  const items = $$("li:not(.empty)", results);
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    if (!items.length) return;
    sel = (sel + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
    items.forEach((li, i) => li.classList.toggle("on", i === sel));
    items[sel].scrollIntoView({ block: "nearest" });
  } else if (e.key === "Enter" && hits[sel]) {
    location.href = hits[sel].href;
    closeSearch();
  }
});
addEventListener("keydown", (e) => {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") { e.preventDefault(); search.hidden ? openSearch() : closeSearch(); }
  else if (e.key === "/" && search.hidden && !/input|textarea/i.test(document.activeElement.tagName)) { e.preventDefault(); openSearch(); }
  else if (e.key === "Escape" && !search.hidden) closeSearch();
});
