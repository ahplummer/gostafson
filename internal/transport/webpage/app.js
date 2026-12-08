"use strict";
const log = document.getElementById("log");
const spinner = document.getElementById("spinner");
const ask = document.getElementById("ask");
const conn = document.getElementById("conn");
const text = document.getElementById("text");

const verbs = ["Pontificating", "Swirling", "Ruminating", "Percolating", "Noodling",
  "Cogitating", "Marinating", "Mulling", "Simmering", "Conjuring", "Untangling",
  "Deliberating", "Musing", "Brewing", "Tinkering", "Woolgathering", "Spelunking",
  "Divining", "Rummaging", "Puzzling", "Whittling", "Daydreaming", "Concocting",
  "Fermenting", "Moseying"];
const frames = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏";

function escapeHTML(s) {
  return s.replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

// [text](https://...) and bare https:// addresses become links that open in a
// new tab. Runs on escaped text, so the address can't break out of href.
function links(h) {
  return h.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<]+)/g, (m, text, url, bare) => {
    let tail = "";
    if (bare) { const t = bare.match(/[.,;:!?)\]]+$/); if (t) { tail = t[0]; bare = bare.slice(0, -tail.length); } }
    const href = url || bare;
    return '<a href="' + href + '" target="_blank" rel="noopener noreferrer">' + (text || bare) + "</a>" + tail;
  });
}

// inline renders one line's spans: `code` (left as is), links, bold, italic.
function inline(line) {
  return line.split(/(`[^`]+`)/).map((part, i) => {
    if (i % 2) return "<code>" + escapeHTML(part.slice(1, -1)) + "</code>";
    return links(escapeHTML(part))
      .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
      .replace(/(^|[^*\w])\*([^*\s][^*]*?)\*(?!\w)/g, "$1<em>$2</em>");
  }).join("");
}

const cells = row => row.trim().replace(/^\||\|$/g, "").split("|").map(c => inline(c.trim()));

// render shows a reply as a formatted page: headings, lists, quotes, tables,
// code blocks, links, bold and italic, then the
// "[profile | model | 1.2s | 34 tok]" footer. All text is escaped first.
function render(src) {
  const lines = src.split("\n");
  let footer = "";
  if (lines.length && /^\[[^\]]*\|[^\]]*\]$/.test(lines[lines.length - 1].trim())) footer = lines.pop();
  const out = [];
  let para = [], list = null, quote = [];
  const flush = () => {
    if (para.length) { out.push("<p>" + para.map(l => l.startsWith("error:") ? '<span class="err">' + inline(l) + "</span>" : inline(l)).join("<br>") + "</p>"); para = []; }
    if (list) { out.push("<" + list.tag + ">" + list.items.map(it => '<li class="d' + it.depth + '">' + inline(it.text) + "</li>").join("") + "</" + list.tag + ">"); list = null; }
    if (quote.length) { out.push("<blockquote>" + quote.map(inline).join("<br>") + "</blockquote>"); quote = []; }
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i], t = line.trim();
    let m;
    if (t.startsWith("```")) {
      flush();
      const code = [];
      for (i++; i < lines.length && !lines[i].trim().startsWith("```"); i++) code.push(lines[i]);
      out.push('<pre class="code">' + code.map(escapeHTML).join("\n") + "</pre>");
    } else if (!t) {
      flush();
    } else if ((m = t.match(/^(#{1,6})\s+(.*)$/))) {
      flush();
      const n = m[1].length <= 3 ? 3 : m[1].length === 4 ? 4 : 5; // replies use ### for sections
      out.push("<h" + n + ">" + inline(m[2].replace(/\s#+$/, "")) + "</h" + n + ">");
    } else if (/^([-*_])(\s*\1){2,}$/.test(t)) {
      flush(); out.push("<hr>");
    } else if (t.includes("|") && i + 1 < lines.length && /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/.test(lines[i + 1])) {
      flush();
      const head = cells(line), rows = [];
      for (i += 2; i < lines.length && lines[i].includes("|") && lines[i].trim(); i++) rows.push(cells(lines[i]));
      i--;
      out.push('<div class="table"><table><thead><tr>' + head.map(c => "<th>" + c + "</th>").join("") + "</tr></thead><tbody>" +
        rows.map(r => "<tr>" + r.map(c => "<td>" + c + "</td>").join("") + "</tr>").join("") + "</tbody></table></div>");
    } else if ((m = line.match(/^(\s*)([-*+]|\d+[.)])\s+(.*)$/))) {
      const tag = /\d/.test(m[2]) ? "ol" : "ul";
      if (para.length || quote.length || (list && list.tag !== tag && m[1].length === 0)) flush();
      if (!list) list = { tag, items: [] };
      list.items.push({ depth: Math.min(Math.floor(m[1].replace(/\t/g, "  ").length / 2), 3), text: m[3] });
    } else if ((m = t.match(/^>\s?(.*)$/))) {
      if (para.length || list) flush();
      quote.push(m[1]);
    } else if (list && /^\s+/.test(line)) {
      list.items[list.items.length - 1].text += " " + t; // a wrapped list item
    } else {
      if (list || quote.length) flush();
      para.push(t);
    }
  }
  flush();
  let html = out.join("");
  if (footer) html += '<span class="footer">' + escapeHTML(footer) + "</span>";
  return html;
}

// copyText puts text on the clipboard. The page is usually plain http on the
// tailnet, where navigator.clipboard doesn't exist, so it falls back to a
// hidden textarea and execCommand.
async function copyText(t) {
  try { await navigator.clipboard.writeText(t); return true; } catch {}
  const ta = document.createElement("textarea");
  ta.value = t; ta.setAttribute("readonly", ""); ta.style.position = "fixed"; ta.style.opacity = "0";
  document.body.appendChild(ta); ta.select();
  let ok = false;
  try { ok = document.execCommand("copy"); } catch {}
  ta.remove();
  return ok;
}

// addReply shows a formatted reply with a button that copies its markdown
// (without the footer).
function addReply(src) {
  const div = document.createElement("div");
  div.className = "msg reply md";
  div.innerHTML = render(src);
  const btn = document.createElement("button");
  btn.className = "copy"; btn.type = "button"; btn.textContent = "copy"; btn.title = "copy as markdown";
  btn.onclick = async () => {
    const raw = src.replace(/\n?\[[^\]\n]*\|[^\]\n]*\]\s*$/, "").trim();
    btn.textContent = (await copyText(raw)) ? "copied" : "copy failed";
    setTimeout(() => { btn.textContent = "copy"; }, 1500);
  };
  div.prepend(btn);
  log.appendChild(div);
  log.scrollTop = log.scrollHeight;
}

function add(cls, content, html) {
  const div = document.createElement("div");
  div.className = "msg " + cls;
  if (html) div.innerHTML = content; else div.textContent = content;
  log.appendChild(div);
  log.scrollTop = log.scrollHeight;
}

// A file the turn saved (PRD D46): open it (shown sandboxed) or download it.
function addFile(e) {
  const div = document.createElement("div");
  div.className = "msg file";
  const open = document.createElement("a");
  open.href = e.url; open.target = "_blank"; open.rel = "noopener"; open.textContent = e.text;
  const dl = document.createElement("a");
  dl.href = e.url + "?download=1"; dl.textContent = "download";
  div.append("saved ", open, " · ", dl, " · @" + e.profile);
  log.appendChild(div);
  log.scrollTop = log.scrollHeight;
}

let spinTimer = null;
function startSpin() {
  stopSpin();
  const start = Date.now();
  let i = 0, verb = verbs[Math.floor(Math.random() * verbs.length)];
  spinner.hidden = false;
  spinTimer = setInterval(() => {
    i++;
    if (i % 45 === 0) {
      let v; do { v = verbs[Math.floor(Math.random() * verbs.length)]; } while (v === verb);
      verb = v;
    }
    spinner.querySelector(".frame").textContent = frames[i % frames.length];
    spinner.querySelector(".verb").textContent = verb;
    spinner.querySelector(".secs").textContent = Math.round((Date.now() - start) / 1000) + "s";
  }, 90);
}
function stopSpin() {
  if (spinTimer) clearInterval(spinTimer);
  spinTimer = null;
  spinner.hidden = true;
}

let busy = false, asking = false, question = "";
let page = null; // the page files' hash from the first ready event
function handle(e) {
  switch (e.type) {
    case "ready":
      // The service was redeployed with a different page: load it.
      if (page && e.page && e.page !== page) { location.reload(); return; }
      page = e.page || page;
      conn.textContent = "connected"; conn.className = "ok"; break;
    case "user": addUser(e); break;
    case "reply":
      addReply(e.text);
      if (reloadAfter) { reloadAfter = false; const note = e.text; loadHistory().then(() => add("note", note)); }
      loadChats();
      break;
    case "busy": busy = true; if (!asking) startSpin(); break;
    case "progress": add("progress", e.text); break;
    case "file": addFile(e); break;
    case "idle": busy = false; stopSpin(); break;
    case "ask":
      asking = true; stopSpin(); question = e.text;
      ask.querySelector(".q").textContent = e.text;
      ask.hidden = false;
      document.getElementById("yes").focus();
      break;
    case "answered":
      asking = false; ask.hidden = true;
      add("asked", question + " → " + e.text);
      if (busy) startSpin();
      break;
  }
}

let source = null;
// Saved conversations (PRD D38): the sidebar lists them; the page draws the
// current one from the saved history, and again after /chat, /new or
// /delete switches it.
const chatsEl = document.getElementById("chats");
let reloadAfter = false;
const closeSide = () => document.body.classList.remove("side-open");
document.getElementById("menu").addEventListener("click", () => document.body.classList.toggle("side-open"));
document.getElementById("scrim").addEventListener("click", closeSide);
document.getElementById("newchat").addEventListener("click", () => {
  reloadAfter = true;
  // in the project being shown: /project starts a new conversation there when
  // the current one is in another project or has messages
  send(filter !== "all" && filter !== lastProject ? "/project " + filter : "/new");
  closeSide();
});

// Filter buttons: "all" and one per project (PRD D42). Picking one only
// filters the list; entering a project follows it, so the sidebar shows the
// current project's conversations. ＋ New conversation starts one in the
// project shown.
let filter = "all";                // "all" or a project name
try { filter = localStorage.getItem("chats-filter") || "all"; } catch {}
let lastProject = null;
const filterEl = document.getElementById("filter");
function setFilter(f) {
  filter = f;
  try { localStorage.setItem("chats-filter", f); } catch {}
  loadChats();
}

async function loadChats() {
  let data;
  try { const r = await fetch("/api/chats"); if (!r.ok) return; data = await r.json(); } catch { return; }
  const project = data.project || "";
  if (project && project !== lastProject && (lastProject !== null || filter !== "all"))
    filter = project;   // entered another project, or the page opened in one: follow it ("all" stays all)
  lastProject = project;
  const projects = data.projects || [];
  if (filter !== "all" && !projects.includes(filter)) filter = "all";   // a project since removed
  try { localStorage.setItem("chats-filter", filter); } catch {}
  filterEl.hidden = projects.length === 0;
  filterEl.textContent = "";
  for (const f of ["all", ...projects]) {
    const b = document.createElement("button"); b.type = "button"; b.textContent = f;
    b.setAttribute("aria-pressed", String(f === filter));
    b.addEventListener("click", () => setFilter(f));
    filterEl.append(b);
  }
  const list = filter === "all" ? data.chats : data.chats.filter(c => c.project === filter);
  chatsEl.textContent = "";
  if (list.length === 0 && filter !== "all") {
    const li = document.createElement("li"); li.className = "empty";
    li.textContent = "no saved conversations in " + filter + " yet";
    chatsEl.append(li);
  }
  for (const c of list) {
    const li = document.createElement("li");
    if (c.current) li.className = "current";
    const label = document.createElement("span"); label.className = "label";
    const m = /^\[([^\]]+)\] (.*)$/.exec(c.label);    // "[travato] Van oil": the project stands out
    if (m) {
      const p = document.createElement("span"); p.className = "proj"; p.textContent = "[" + m[1] + "] ";
      label.append(p, document.createTextNode(m[2]));
    } else label.textContent = c.label;
    const meta = document.createElement("span"); meta.className = "meta";
    meta.textContent = c.when + (c.profile ? " · @" + c.profile : "") + " · " + c.messages + " messages";
    // ⋯ opens "move to": the other projects and none (/move, PRD D42)
    const more = document.createElement("button");
    more.type = "button"; more.className = "more"; more.textContent = "⋯";
    more.title = "Move to another project"; more.setAttribute("aria-label", "Move " + c.label);
    const menu = document.createElement("div"); menu.className = "movemenu"; menu.hidden = true;
    const head = document.createElement("span"); head.textContent = "move to:"; menu.append(head);
    for (const p of [...(data.projects || []), ""]) {
      if (p === (c.project || "")) continue;
      const b = document.createElement("button"); b.type = "button"; b.textContent = p || "no project";
      b.addEventListener("click", ev => { ev.stopPropagation(); menu.hidden = true; send("/move " + (p || "none") + " " + c.id); });
      menu.append(b);
    }
    more.addEventListener("click", ev => { ev.stopPropagation(); menu.hidden = !menu.hidden; });
    li.append(more, label, meta, menu);
    li.title = c.label;
    li.addEventListener("click", () => { if (!c.current) { reloadAfter = true; send("/chat " + c.id); } closeSide(); });
    chatsEl.append(li);
  }
}

async function loadHistory() {
  let msgs;
  try { const r = await fetch("/api/history"); if (!r.ok) return; msgs = await r.json(); } catch { return; }
  log.textContent = "";
  for (const m of msgs) {
    if (m.role === "user") addUser({ text: m.text, images: m.images });
    else {
      for (const f of m.files || []) addFile({ profile: f.profile, text: f.path, url: f.url });
      addReply(m.text);
    }
  }
}

function connect() {
  log.textContent = "";
  loadHistory();
  loadChats();
  source = new EventSource("/api/events");
  source.onmessage = m => handle(JSON.parse(m.data));
  source.onerror = () => {
    conn.textContent = "reconnecting…"; conn.className = "down";
    if (source.readyState === EventSource.CLOSED) { setTimeout(connect, 3000); }
  };
}

// Images: picked, pasted or dropped. Each is scaled to at most 1568 px on
// its long side before upload (the server checks again).
const attachments = document.getElementById("attachments");
const fileInput = document.getElementById("file");
let pending = [];        // [{name, blob, url}] waiting to be sent
let sentPreviews = [];   // preview URLs of messages this page sent, matched to "user" events

function showAttachments() {
  attachments.textContent = "";
  attachments.hidden = pending.length === 0;
  pending.forEach((p, i) => {
    const chip = document.createElement("div"); chip.className = "chip";
    let img;
    if (p.doc) { img = document.createElement("div"); img.className = "doc"; img.textContent = "📄 " + p.name; }
    else { img = document.createElement("img"); img.src = p.url; img.alt = p.name; }
    const x = document.createElement("button"); x.type = "button"; x.textContent = "×"; x.title = "Remove";
    x.onclick = () => { if (p.url) URL.revokeObjectURL(p.url); pending.splice(i, 1); showAttachments(); };
    chip.append(img, x); attachments.append(chip);
  });
}

async function shrink(file) {
  try {
    const bmp = await createImageBitmap(file);
    const scale = Math.min(1, 1568 / Math.max(bmp.width, bmp.height));
    if (scale === 1 && file.size < 4 << 20) return file;
    const c = document.createElement("canvas");
    c.width = Math.round(bmp.width * scale); c.height = Math.round(bmp.height * scale);
    c.getContext("2d").drawImage(bmp, 0, 0, c.width, c.height);
    const type = file.type === "image/png" ? "image/png" : "image/jpeg";
    return await new Promise(res => c.toBlob(b => res(b || file), type, 0.9));
  } catch { return file; } // the server can still read (and scale) it
}

async function addFiles(files) {
  for (const f of files) {
    if (pending.length >= 4) { add("note", "up to 4 files per message"); break; }
    if (!f.type.startsWith("image/")) {
      if (!/\.(pdf|txt|md|markdown|csv)$/i.test(f.name)) { add("note", f.name + ": I can take images, PDFs and text files"); continue; }
      if (f.size > 20 << 20) { add("note", f.name + " is over 20 MB"); continue; }
      pending.push({ name: f.name, blob: f, doc: true }); // a document for the project
      continue;
    }
    const blob = await shrink(f);
    pending.push({ name: f.name || "pasted.png", blob, url: URL.createObjectURL(blob) });
  }
  showAttachments();
}

function toBase64(blob) {
  return new Promise((res, rej) => {
    const r = new FileReader();
    r.onload = () => res(String(r.result).split(",", 2)[1]);
    r.onerror = rej;
    r.readAsDataURL(blob);
  });
}

function addUser(e) {
  const div = document.createElement("div");
  div.className = "msg user";
  div.textContent = e.text || "";
  if (e.files && e.files.length) {
    const docs = document.createElement("div"); docs.className = "thumbs";
    docs.textContent = e.files.map(n => "📄 " + n).join("  ");
    div.append(docs);
  }
  if (e.images) {
    const thumbs = document.createElement("div"); thumbs.className = "thumbs";
    const mine = sentPreviews.shift();
    if (mine) {
      for (const url of mine) { const img = document.createElement("img"); img.src = url; thumbs.append(img); }
    } else {
      thumbs.textContent = "🖼 " + e.images + (e.images === 1 ? " image" : " images");
    }
    div.append(thumbs);
  }
  log.appendChild(div);
  log.scrollTop = log.scrollHeight;
}

async function send(t, items = []) {
  const images = [], files = [];
  for (const p of items) (p.doc ? files : images).push({ name: p.name, data: await toBase64(p.blob) });
  const imgs = items.filter(p => !p.doc);
  if (imgs.length) sentPreviews.push(imgs.map(p => p.url));
  const r = await fetch("/api/send", {
    method: "POST", headers: { "Content-Type": "application/json", "X-Gostafson": "1" },
    body: JSON.stringify({ text: t, images, files }),
  });
  if (r.status === 401) location.reload();
  else if (!r.ok) add("note", "send failed: " + r.status + " " + (await r.text()));
}

document.getElementById("compose").addEventListener("submit", ev => {
  ev.preventDefault();
  const t = text.value.trim();
  if (!t && !pending.length) return;
  if (/^\/(chat|new|reset|delete|project)\b/.test(t)) reloadAfter = true; // these can switch the conversation
  const imgs = pending; pending = []; showAttachments();
  text.value = ""; text.style.height = "";
  send(t, imgs);
});
document.getElementById("attach").addEventListener("click", () => fileInput.click());
fileInput.addEventListener("change", () => { addFiles([...fileInput.files]); fileInput.value = ""; });
text.addEventListener("paste", ev => {
  const files = [...(ev.clipboardData?.files || [])];
  if (files.length) { ev.preventDefault(); addFiles(files); }
});
document.addEventListener("dragover", ev => { ev.preventDefault(); document.body.classList.add("dragging"); });
document.addEventListener("dragleave", ev => { if (!ev.relatedTarget) document.body.classList.remove("dragging"); });
document.addEventListener("drop", ev => {
  ev.preventDefault(); document.body.classList.remove("dragging");
  addFiles([...(ev.dataTransfer?.files || [])]);
});
text.addEventListener("keydown", ev => {
  if (ev.key === "Enter" && !ev.shiftKey && !ev.isComposing) {
    ev.preventDefault();
    document.getElementById("compose").requestSubmit();
  }
});
text.addEventListener("input", () => { text.style.height = ""; text.style.height = text.scrollHeight + "px"; });
document.getElementById("yes").addEventListener("click", () => send("yes"));
document.getElementById("no").addEventListener("click", () => send("no"));

connect();
