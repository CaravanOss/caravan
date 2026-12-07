"use strict";
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;

/* ── Nav background once scrolled ───────────────── */
const nav = $("#nav");
const onScrollNav = () => nav.classList.toggle("scrolled", scrollY > 40);
addEventListener("scroll", onScrollNav, { passive: true });
onScrollNav();

/* ── Headline: word by word ─────────────────────── */
for (const el of $$(".split")) {
  let i = 0;
  el.innerHTML = el.innerHTML
    .split(/(<br\s*\/?>)/)
    .map((part) => (part.startsWith("<br") ? part : part.split(/(\s+)/).map((w) => (w.trim() ? `<span class="w" style="--i:${i++}">${w}</span>` : w)).join("")))
    .join("");
}

/* ── Stars ──────────────────────────────────────── */
const starCanvas = $("#stars");
if (starCanvas) {
  const ctx = starCanvas.getContext("2d");
  let stars = [];
  const size = () => {
    const r = starCanvas.getBoundingClientRect();
    const dpr = Math.min(devicePixelRatio || 1, 2);
    starCanvas.width = r.width * dpr;
    starCanvas.height = r.height * dpr;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const n = Math.round((r.width * r.height) / 5200);
    stars = Array.from({ length: n }, () => ({
      x: Math.random() * r.width,
      y: Math.random() * r.height * Math.random(), // denser near the top
      r: Math.random() * 1.1 + 0.25,
      p: Math.random() * Math.PI * 2,
      s: 0.6 + Math.random() * 1.6,
    }));
  };
  const draw = (t) => {
    const w = starCanvas.width, h = starCanvas.height;
    ctx.clearRect(0, 0, w, h);
    for (const s of stars) {
      const a = reduced ? 0.7 : 0.35 + 0.65 * (0.5 + 0.5 * Math.sin(t / 1000 * s.s + s.p));
      ctx.globalAlpha = a;
      ctx.fillStyle = s.r > 1 ? "#fff4dc" : "#ffffff";
      ctx.beginPath();
      ctx.arc(s.x, s.y, s.r, 0, Math.PI * 2);
      ctx.fill();
    }
    if (!reduced) requestAnimationFrame(draw);
  };
  size();
  addEventListener("resize", size);
  requestAnimationFrame(draw);
}

/* ── Parallax dunes ─────────────────────────────── */
const hero = $("#hero");
const layers = $$("[data-depth]", hero);
let mx = 0, my = 0;
if (!reduced && hero) {
  hero.addEventListener("pointermove", (e) => {
    const r = hero.getBoundingClientRect();
    mx = (e.clientX - r.left) / r.width - 0.5;
    my = (e.clientY - r.top) / r.height - 0.5;
    paintParallax();
  });
}
function paintParallax() {
  const sy = Math.min(scrollY, 900);
  for (const l of layers) {
    const d = +l.dataset.depth;
    l.style.transform = `translate3d(${(-mx * d).toFixed(1)}px, ${(-my * d * 0.4 - sy * d * 0.006).toFixed(1)}px, 0)`;
  }
}

/* ── Product window: tilt on scroll, scale canvas ─ */
const appwin = $("#appwin");
const outer = $("#canvas-outer");
const canvas = $("#canvas");
function fitCanvas() {
  const s = outer.clientWidth / 1000;
  outer.style.setProperty("--s", s);
  canvas.style.setProperty("--s", s);
}
new ResizeObserver(fitCanvas).observe(outer);
fitCanvas();
function tilt() {
  const p = Math.min(1, Math.max(0, scrollY / 420));
  appwin.style.setProperty("--tilt", `${(14 * (1 - p)).toFixed(2)}deg`);
  appwin.style.setProperty("--sc", (0.94 + 0.06 * p).toFixed(3));
}

/* ── Scroll-driven bits: rail, statement words ──── */
const railWrap = $(".rail-wrap");
const railFill = $("#rail-fill");
const railNodes = $$(".rail-node");
const statement = $("#statement");
// split statement into words
(function splitWords(node) {
  for (const child of [...node.childNodes]) {
    if (child.nodeType === 3) {
      const frag = document.createDocumentFragment();
      for (const part of child.textContent.split(/(\s+)/)) {
        if (!part) continue;
        if (/^\s+$/.test(part)) frag.append(part);
        else { const s = document.createElement("span"); s.className = "wd"; s.textContent = part; frag.append(s); }
      }
      child.replaceWith(frag);
    } else if (child.nodeType === 1) splitWords(child);
  }
})(statement);
const words = $$(".wd", statement);

function onScroll() {
  tilt();
  paintParallax();
  // statement: light words as it crosses the viewport
  const r = statement.getBoundingClientRect();
  const p = Math.min(1, Math.max(0, (innerHeight * 0.85 - r.top) / (r.height + innerHeight * 0.35)));
  const lit = Math.round(p * words.length);
  words.forEach((w, i) => w.classList.toggle("lit", i < lit));
  // rail
  const rr = railWrap.getBoundingClientRect();
  const mid = innerHeight * 0.55;
  const h = Math.min(100, Math.max(0, ((mid - rr.top - 150) / (rr.height - 150)) * 100));
  railFill.style.setProperty("--h", h + "%");
  for (const n of railNodes) n.classList.toggle("lit", n.getBoundingClientRect().top < mid);
}
addEventListener("scroll", () => requestAnimationFrame(onScroll), { passive: true });
addEventListener("resize", onScroll);
onScroll();

/* ── Reveal on scroll ───────────────────────────── */
$$("#review p").forEach((p, i) => p.style.setProperty("--i", i));
const io = new IntersectionObserver((entries) => {
  for (const e of entries) if (e.isIntersecting) { e.target.classList.add("in"); io.unobserve(e.target); }
}, { rootMargin: "0px 0px -10% 0px" });
$$(".reveal").forEach((el) => io.observe(el));

/* run a callback while an element is on screen */
function whileVisible(el, start, stop) {
  let on = false;
  new IntersectionObserver(([e]) => {
    if (e.isIntersecting && !on) { on = true; start(); }
    else if (!e.isIntersecting && on) { on = false; stop && stop(); }
  }, { threshold: 0.15 }).observe(el);
}

/* ── Hero canvas scenes ─────────────────────────── */
const dock = $(".dock");
const tabs = $$(".dock button");
const inspector = $("#inspector");
const activity = $("#activity");
const SCENES = ["detect", "plan", "sync", "heal", "rollback"];
const DUR = 6500;
dock.style.setProperty("--dur", DUR + "ms");
let timers = [];
let auto = null;
let sceneIndex = 0;
let clock = 12 * 3600 + 4 * 60 + 1;

const at = (ms, fn) => timers.push(setTimeout(fn, ms));
const clearTimers = () => { timers.forEach(clearTimeout); timers = []; };
const fmt = (s) => [Math.floor(s / 3600), Math.floor(s / 60) % 60, s % 60].map((n) => String(n).padStart(2, "0")).join(":");
function act(text) {
  clock += 1 + Math.floor(Math.random() * 3);
  const li = document.createElement("li");
  li.innerHTML = `<time>${fmt(clock)}</time><span>${text}</span>`;
  activity.prepend(li);
  while (activity.children.length > 3) activity.lastChild.remove();
}
function pill(id, cls, text) {
  const p = $("#" + id);
  p.className = "pill " + cls;
  p.lastElementChild.textContent = text;
}
function flag(sel, cls) {
  const n = $(sel, canvas);
  n.classList.remove("flag-warn", "flag-err", "flag-ok");
  if (cls) n.classList.add(cls);
}
function hot(...ids) {
  $$(".edge", canvas).forEach((e) => e.classList.remove("hot", "bad"));
  for (const id of ids) {
    const [name, kind] = id.split(":");
    $("#" + name, canvas).classList.add(kind || "hot");
  }
}
function packets(...names) {
  $$(".pkt", canvas).forEach((p) => p.classList.toggle("on", names.includes([...p.classList].find((c) => c.startsWith("p-")))));
}
function panel(html) {
  inspector.classList.add("swap");
  at(220, () => { inspector.innerHTML = html; inspector.classList.remove("swap"); });
}
const hub = (t) => ($("#hub-status").textContent = t);
const commit = (sha, msg) => { $("#sha").textContent = sha; $("#commit-msg").textContent = msg; };

function base({ fresh = false } = {}) {
  commit(fresh ? "9f1f47a" : "204d378", fresh ? "storefront: 5.2.0, one more replica" : "Deploy the shop");
  $(".n-repo").classList.remove("fresh");
  pill("st-store", "ok", "Synced");
  pill("st-pay", "ok", "Synced");
  $("#al-store").textContent = "2/2";
  $("#al-pay").textContent = "4/4";
  flag(".a-store"); flag(".a-pay");
  hot(); packets();
  hub("Watching 3 applications");
}

const diffHTML = `
  <div class="insp-h"><span class="dot warn"></span>storefront <span class="k">2 changes</span></div>
  <div class="insp-diff">
    <p class="h" style="--i:0">Meta › version</p>
    <p class="d" style="--i:1">− 5.1.2</p><p class="a" style="--i:2">+ 5.2.0</p>
    <p class="h" style="--i:3">Group app › Count</p>
    <p class="d" style="--i:4">− 2</p><p class="a" style="--i:5">+ 3</p>
  </div>
  <div class="insp-foot">Nomad will: <b>1 allocation to start, 2 to update</b></div>`;

const scenes = {
  detect() {
    base();
    panel(`<div class="insp-h"><svg class="ni sm"><use href="#i-commit"/></svg>Latest in Git <span class="k">main</span></div>
      <div class="insp-commit"><b>Deploy the shop</b><small>204d378 · deployed</small></div>
      <div class="insp-foot" style="margin-top:12px">Waiting for the next push…</div>`);
    at(700, () => {
      $(".n-repo").classList.add("fresh");
      commit("9f1f47a", "storefront: 5.2.0, one more replica");
      hot("e-repo"); packets("p-repo");
      hub("Refreshing storefront…");
      act("Push to <b>main</b> · GitHub webhook");
      panel(`<div class="insp-h"><svg class="ni sm"><use href="#i-commit"/></svg>New commit <span class="k">main</span></div>
        <div class="insp-commit"><b>storefront: 5.2.0, one more replica</b><small>9f1f47a · Ada · just now</small></div>
        <div class="insp-foot" style="margin-top:12px">Rendering <b>apps/storefront</b> with Nomad's parser…</div>`);
    });
    at(2300, () => {
      hot("e-a"); packets();
      pill("st-store", "warn", "Out of sync");
      flag(".a-store", "flag-warn");
      hub("1 application out of sync");
      act("storefront · 2 changes from Git");
    });
  },
  plan() {
    base({ fresh: true });
    pill("st-store", "warn", "Out of sync"); flag(".a-store", "flag-warn");
    hot("e-a");
    hub("Planning storefront with Nomad…");
    panel(diffHTML);
    at(1500, () => { hub("Plan ready · review, then sync"); act("Planned storefront · 1 to start, 2 to update"); });
  },
  sync() {
    base({ fresh: true });
    pill("st-store", "info", "Syncing"); flag(".a-store", "flag-warn");
    hot("e-a"); packets("p-a");
    hub("Syncing storefront · wave 0");
    act("Sync started by <b>you</b> · 9f1f47a");
    panel(`<div class="insp-h"><span class="spin"></span>Syncing storefront <span class="k">op 8a6d1265</span></div>
      <ul class="insp-steps" id="steps">
        <li class="now"><span class="ic"></span>Register job storefront<span class="t">wave 0</span></li>
        <li><span class="ic"></span>Wait for the deployment<span class="t">3 allocs</span></li>
        <li><span class="ic"></span>Run PostSync smoke-test<span class="t">hook</span></li>
      </ul><div class="bar"><i id="sbar"></i></div>`);
    const step = (n) => {
      const li = $$("#steps li");
      li.forEach((l, i) => { l.className = i < n ? "done" : i === n ? "now" : ""; });
      const b = $("#sbar"); if (b) b.style.width = Math.round((n / 3) * 100) + "%";
    };
    at(400, () => step(0));
    at(1500, () => { step(1); $("#al-store").textContent = "2/3"; });
    at(2900, () => { step(2); $("#al-store").textContent = "3/3"; });
    at(4100, () => {
      step(3);
      pill("st-store", "ok", "Synced"); flag(".a-store", "flag-ok");
      packets(); hot();
      hub("Watching 3 applications");
      act("Sync succeeded · storefront healthy");
    });
  },
  heal() {
    base({ fresh: true });
    $("#al-store").textContent = "3/3";
    panel(`<div class="insp-h"><span class="dot ok"></span>payments-api <span class="k">self-heal on</span></div>
      <div class="insp-foot">Comparing Nomad with Git every few seconds.</div>`);
    at(800, () => {
      pill("st-pay", "err", "Drift"); flag(".a-pay", "flag-err");
      $("#al-pay").textContent = "1/4";
      hot("e-b:bad"); packets("p-b");
      hub("Drift on payments-api");
      act("payments-api · Count changed in Nomad");
      panel(`<div class="insp-alert" id="alert">Changed in Nomad by hand: <b>Count 4 → 1</b></div>
        <div class="insp-diff"><p class="h" style="--i:0">Group api › Count</p><p class="d" style="--i:1">− 1  (in Nomad)</p><p class="a" style="--i:2">+ 4  (in Git)</p></div>`);
    });
    at(2700, () => {
      pill("st-pay", "info", "Self-healing");
      hot("e-b"); packets("p-b2");
      hub("Restoring payments-api…");
    });
    at(4000, () => {
      pill("st-pay", "ok", "Synced"); flag(".a-pay", "flag-ok");
      $("#al-pay").textContent = "4/4";
      hot(); packets();
      hub("Watching 3 applications");
      act("Self-heal · payments-api back to Git");
      const a = $("#alert"); if (a) { a.classList.add("fixed"); a.innerHTML = "Reverted to Git in <b>3 seconds</b>"; }
    });
  },
  rollback() {
    base({ fresh: true });
    $("#al-store").textContent = "3/3";
    panel(`<div class="insp-h"><svg class="ni sm"><use href="#i-undo"/></svg>History <span class="k">storefront</span></div>
      <ul class="insp-hist" id="hist">
        <li><span class="dot ok"></span><div class="m"><b>storefront: 5.2.0, one more replica</b><small>9f1f47a · 4 min ago</small></div><span class="tag">Current</span></li>
        <li><span class="dot ok"></span><div class="m"><b>Deploy the shop</b><small>204d378 · yesterday</small></div><span class="tag">Roll back</span></li>
        <li><span class="dot err"></span><div class="m"><b>Try the new cache</b><small>3f2a9c1 · 2 days ago</small></div><span class="tag">Roll back</span></li>
      </ul>`);
    at(1300, () => {
      const li = $$("#hist li");
      if (li[1]) { li[1].classList.add("sel"); li[1].lastElementChild.textContent = "Rolling back…"; }
      pill("st-store", "info", "Syncing"); flag(".a-store", "flag-warn");
      hot("e-a"); packets("p-a");
      hub("Deploying 204d378 again…");
      act("Rollback of storefront to 204d378");
    });
    at(3300, () => {
      const li = $$("#hist li");
      if (li[1]) li[1].lastElementChild.textContent = "Deployed";
      if (li[0]) li[0].lastElementChild.textContent = "Newer";
      pill("st-store", "pin", "Pinned · 204d378"); flag(".a-store", "flag-ok");
      $("#al-store").textContent = "2/2";
      hot(); packets();
      hub("storefront stays on 204d378");
      act("storefront healthy on 204d378");
    });
  },
};

function play(name, { user = false } = {}) {
  clearTimers();
  sceneIndex = SCENES.indexOf(name);
  canvas.dataset.scene = name;
  tabs.forEach((t) => {
    const on = t.dataset.scene === name;
    t.classList.toggle("on", on);
    t.setAttribute("aria-selected", on);
    // restart the progress bar
    const bar = t.querySelector("i");
    bar.style.animation = "none"; void bar.offsetWidth; bar.style.animation = "";
  });
  scenes[name]();
  clearTimeout(auto);
  auto = setTimeout(() => play(SCENES[(sceneIndex + 1) % SCENES.length]), user ? DUR + 2500 : DUR);
}
tabs.forEach((t) => t.addEventListener("click", () => play(t.dataset.scene, { user: true })));
let started = false;
whileVisible(appwin, () => {
  dock.classList.remove("paused");
  if (!started) { started = true; act("Caravan agent started · 3 applications"); play("detect"); }
  else play(SCENES[sceneIndex]);
}, () => { clearTimers(); clearTimeout(auto); dock.classList.add("paused"); });

/* ── Waves stepper ──────────────────────────────── */
const wsteps = $$(".wstep");
const wline = $(".wline i");
let wtimer;
whileVisible($(".waves"), () => {
  let n = 0;
  const tick = () => {
    wsteps.forEach((s, i) => { s.classList.toggle("done", i < n); s.classList.toggle("now", i === n); });
    wline.style.setProperty("--w", Math.min(100, (Math.max(0, n - 0.5) / 3) * 100) + "%");
    wline.style.width = Math.min(100, (n / 3) * 100) + "%";
    n = n > 4 ? 0 : n + 1;
    wtimer = setTimeout(tick, n === 0 ? 1800 : 1000);
  };
  tick();
}, () => clearTimeout(wtimer));

/* ── Terminal ───────────────────────────────────── */
const term = $("#term code");
const SCRIPT = [
  ["caravan app list", `<span class="dm">NAME          SYNC       HEALTH       NAMESPACE  REVISION  AUTO-SYNC</span>
payments-api  Synced     Healthy      payments   9f1f47a   yes
search        Synced     Progressing  search     2c81d0e   no
storefront    <span class="wn">OutOfSync</span>  Healthy      shop       204d378   no`],
  ["caravan app diff storefront", `~ job "storefront" (apps/storefront/storefront.nomad.hcl)
    ~ Meta version: "5.1.2" => "5.2.0"
    ~ Group app › Count: "2" => "3"
    <span class="in">» app: 1 allocation to start</span>`],
  ["caravan app sync storefront --wait", `Sync started (operation 8a6d1265).
  <span class="ok">Succeeded</span> update   job/storefront — registered`],
  ["caravan app wait storefront --healthy", `storefront is <span class="ok">Synced</span> and <span class="ok">Healthy</span>.`],
];
let termTimer, termRun = 0;
function runTerm() {
  const run = ++termRun;
  let html = "";
  let i = 0;
  const sleep = (ms) => new Promise((r) => (termTimer = setTimeout(r, ms)));
  (async () => {
    while (run === termRun) {
      const [cmd, out] = SCRIPT[i];
      let typed = "";
      for (const ch of cmd) {
        if (run !== termRun) return;
        typed += ch;
        term.innerHTML = html + `<span class="p">$</span> ${typed}<span class="caret"></span>`;
        await sleep(28 + Math.random() * 45);
      }
      await sleep(350);
      html += `<span class="p">$</span> ${cmd}\n<span class="o">${out}</span>\n\n`;
      term.innerHTML = html + `<span class="p">$</span> <span class="caret"></span>`;
      await sleep(1400);
      i++;
      if (i === SCRIPT.length) { await sleep(1800); i = 0; html = ""; }
    }
  })();
}
whileVisible($("#term"), runTerm, () => { termRun++; clearTimeout(termTimer); });

/* ── Editor & install tabs, copy ────────────────── */
function tabset(buttons, attr) {
  buttons.forEach((b) => b.addEventListener("click", () => {
    buttons.forEach((x) => { x.classList.toggle("on", x === b); $("#" + x.dataset[attr]).classList.toggle("on", x === b); });
  }));
}
tabset($$(".ed-tabs button"), "file");
tabset($$(".itabs button"), "inst");
$("#copy-inst").addEventListener("click", async (e) => {
  const btn = e.currentTarget;
  const text = $(".ipane.on").textContent.split("\n").map((l) => l.replace(/^\$ /, "").replace(/\s+# .*$/, "")).join("\n").trim();
  try { await navigator.clipboard.writeText(text); btn.classList.add("done"); btn.lastElementChild.textContent = "Copied"; }
  catch { btn.lastElementChild.textContent = "Select it"; }
  setTimeout(() => { btn.classList.remove("done"); btn.lastElementChild.textContent = "Copy"; }, 1600);
});

/* ── Bento: logs, command menu, swatches, glow ──── */
const logs = $("#logs");
const LOGS = [
  ["i", "GET /api/cart 200 12ms"], ["i", "GET /api/products?page=2 200 31ms"], ["i", "POST /api/cart/items 201 18ms"],
  ["w", "slow query: products.search 412ms"], ["i", "GET /healthz 200 1ms"], ["i", "cache hit ratio 0.94"],
  ["i", "POST /api/checkout 200 88ms"], ["i", "GET /api/cart 200 9ms"], ["i", "worker: 3 jobs processed"],
];
let logTimer, logN = 0, logClock = 12 * 3600 + 4 * 60;
whileVisible(logs, () => {
  const tick = () => {
    const [lv, msg] = LOGS[logN++ % LOGS.length];
    logClock += 1;
    const d = document.createElement("div");
    d.innerHTML = `<span class="ts">${fmt(logClock)}</span><span class="lv-${lv}">${lv === "w" ? "WARN" : "INFO"}</span> ${msg}`;
    logs.append(d);
    while (logs.children.length > 9) logs.firstChild.remove();
    logTimer = setTimeout(tick, 500 + Math.random() * 700);
  };
  tick();
}, () => clearTimeout(logTimer));

const cmdk = $("#cmdk-typed");
const items = $$(".cmdk li");
let ckTimer;
whileVisible(cmdk.closest(".cmdk"), () => {
  const words = ["sync store", "refresh store", "payments"];
  let w = 0;
  const type = async () => {
    const word = words[w++ % words.length];
    for (let i = 0; i <= word.length; i++) { cmdk.textContent = word.slice(0, i); await new Promise((r) => (ckTimer = setTimeout(r, 70))); }
    items.forEach((li, i) => li.classList.toggle("on", i === (w - 1) % 3));
    ckTimer = setTimeout(type, 1800);
  };
  type();
}, () => clearTimeout(ckTimer));

const sw = $$(".swatches i");
let swN = 0;
setInterval(() => { sw.forEach((s, i) => s.classList.toggle("on", i === swN % sw.length)); swN++; }, 1400);

for (const t of $$(".tile")) {
  t.addEventListener("pointermove", (e) => {
    const r = t.getBoundingClientRect();
    t.style.setProperty("--mx", e.clientX - r.left + "px");
    t.style.setProperty("--my", e.clientY - r.top + "px");
  });
}
