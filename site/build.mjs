// Builds the website into dist/site: `node site/build.mjs`, or `make site`.
//
// The landing page and the assets are copied as they are. Each file of docs/pages/
// becomes its own page, /docs/<slug>/, from docs/layout.html and docs/nav.json, so
// search engines can index it. The sitemap and the search index follow from them.
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const ORIGIN = "https://caravan.nemiche.com";
const src = dirname(fileURLToPath(import.meta.url));
const out = join(src, "../dist/site");
const read = (path) => readFileSync(join(src, path), "utf8");
const write = (path, text) => {
  mkdirSync(dirname(join(out, path)), { recursive: true });
  writeFileSync(join(out, path), text);
};

const escapeHtml = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
const entities = { "&lt;": "<", "&gt;": ">", "&quot;": '"', "&nbsp;": " ", "&amp;": "&" };
const textOf = (html) => html.replace(/<[^>]+>/g, "").replace(/&(lt|gt|quot|nbsp|amp);/g, (e) => entities[e]).replace(/\s+/g, " ").trim();
const slugify = (s) => s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/(^-|-$)/g, "");
const pathOf = (page) => (page.slug === "introduction" ? "/docs/" : `/docs/${page.slug}/`);

const nav = JSON.parse(read("docs/nav.json"));
const pages = nav.flatMap((g) => g.pages.map((p) => ({ ...p, group: g.group })));
const layout = read("docs/layout.html");
const chevron = '<svg viewBox="0 0 24 24"><path d="M6 9l6 6 6-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';

for (const file of readdirSync(join(src, "docs/pages"))) {
  if (!pages.some((p) => `${p.slug}.html` === file)) throw new Error(`docs/pages/${file} is missing from docs/nav.json`);
}

rmSync(out, { recursive: true, force: true });
const sources = ["build.mjs", "docs/layout.html", "docs/nav.json", "docs/pages"];
cpSync(src, out, { recursive: true, filter: (path) => !sources.includes(relative(src, path)) });

const search = [];
pages.forEach((page, i) => {
  const path = pathOf(page);
  const heads = [];
  const content = read(`docs/pages/${page.slug}.html`).trimEnd().replace(/<(h[23])>(.*?)<\/\1>/g, (_, tag, html) => {
    const title = textOf(html);
    const id = slugify(title);
    if (heads.some((h) => h.id === id)) throw new Error(`docs/pages/${page.slug}.html: two headings have the id "${id}"`);
    heads.push({ tag, title, id });
    return `<${tag} id="${id}">${html}<a class="anchor" href="#${id}" aria-label="Link to this section">#</a></${tag}>`;
  });

  // One entry for the page, then one per section: the text up to the next heading.
  const plain = content.replace(/<a class="anchor".*?<\/a>/g, "").replace(/<\/(p|li|h\d|td|th|pre|div)>/g, "$& ");
  search.push({ title: page.title, where: page.group, href: path, text: textOf(plain) });
  plain.split(/<h[23] id="[^"]+">.*?<\/h[23]>/).slice(1).forEach((html, n) => {
    search.push({ title: heads[n].title, where: page.title, href: `${path}#${heads[n].id}`, text: textOf(html) });
  });

  const [prev, next] = [pages[i - 1], pages[i + 1]];
  const crumbs = [{ name: "Caravan", path: "/" }, { name: "Docs", path: "/docs/" }];
  if (path !== "/docs/") crumbs.push({ name: page.title, path });
  const values = {
    slug: page.slug,
    url: ORIGIN + path,
    seoTitle: escapeHtml(page.seoTitle),
    description: escapeHtml(page.description),
    content,
    jsonld: JSON.stringify({
      "@context": "https://schema.org",
      "@graph": [
        {
          "@type": "TechArticle",
          headline: page.seoTitle,
          description: page.description,
          url: ORIGIN + path,
          image: `${ORIGIN}/assets/og.png`,
          inLanguage: "en",
          isPartOf: { "@id": `${ORIGIN}/#website` },
          about: { "@id": `${ORIGIN}/#software` },
        },
        {
          "@type": "BreadcrumbList",
          itemListElement: crumbs.map((c, n) => ({ "@type": "ListItem", position: n + 1, name: c.name, item: ORIGIN + c.path })),
        },
      ],
    }).replace(/</g, "\\u003c"),
    sidebar: nav.map((g) => `
      <div class="side-group">
        <button type="button" aria-expanded="true">${escapeHtml(g.group)}${chevron}</button>
        <ul>${g.pages.map((p) => `<li><a href="${pathOf(p)}"${p.slug === page.slug ? ' class="on" aria-current="page"' : ""}>${escapeHtml(p.title)}</a></li>`).join("")}</ul>
      </div>`).join("") + "\n    ",
    crumbs: `<a href="/docs/">Docs</a><span class="sep">›</span><span>${escapeHtml(page.group)}</span><span class="sep">›</span><span style="color:var(--text)">${escapeHtml(page.title)}</span>`,
    pager:
      (prev ? `<a class="prev" href="${pathOf(prev)}"><small>← Previous</small><b>${escapeHtml(prev.title)}</b></a>` : "") +
      (next ? `<a class="next" href="${pathOf(next)}"><small>Next →</small><b>${escapeHtml(next.title)}</b></a>` : ""),
    toc: heads.map((h) => `<li><a${h.tag === "h3" ? ' class="l3"' : ""} href="#${h.id}">${escapeHtml(h.title)}</a></li>`).join(""),
    tocHidden: heads.length ? "" : ' style="visibility:hidden"',
  };
  write(`${path}index.html`, layout.replace(/\{\{(\w+)\}\}/g, (_, key) => {
    if (!(key in values)) throw new Error(`docs/layout.html: unknown placeholder {{${key}}}`);
    return values[key];
  }));
});

write("docs/search.json", JSON.stringify(search));
write("sitemap.xml", `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${["/", ...pages.map(pathOf)].map((p) => `  <url><loc>${ORIGIN}${p}</loc></url>`).join("\n")}
</urlset>
`);

// Fail on broken internal links rather than publish them.
const html = readdirSync(out, { recursive: true }).filter((f) => f.endsWith(".html"));
const broken = [];
for (const file of html) {
  const text = readFileSync(join(out, file), "utf8");
  const base = `${ORIGIN}/${file.replace(/index\.html$/, "")}`;
  for (const [, link] of text.matchAll(/\s(?:href|src)="([^"]+)"/g)) {
    const url = new URL(link, base);
    if (url.origin !== ORIGIN) continue;
    const target = url.pathname.endsWith("/") ? `${url.pathname}index.html` : url.pathname;
    const id = decodeURIComponent(url.hash.slice(1));
    if (!existsSync(join(out, target))) broken.push(`${file}: ${link}`);
    else if (id && !readFileSync(join(out, target), "utf8").includes(`id="${id}"`)) broken.push(`${file}: ${link} (no such section)`);
  }
}
if (broken.length) throw new Error(`Broken links:\n${broken.join("\n")}`);
console.log(`Built ${html.length} pages into ${relative(process.cwd(), out)}`);
