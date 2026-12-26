"use strict";
const $ = (id) => document.getElementById(id);
const el = (tag, props = {}, ...kids) => {
  const n = Object.assign(document.createElement(tag), props);
  n.append(...kids.filter((k) => k !== null && k !== undefined));
  return n;
};
const rupees = (n) => "₹" + Number(n).toLocaleString("en-IN");
const example = "Two sales staff left. I need replacements by Monday, same as last time.";

// What a person's state means on screen: [colour class, group].
const groups = [
  ["s-asked", "asked"], ["s-pay", "wants other pay"], ["s-backup", "waiting list"],
  ["s-held", "has a place"], ["s-extra", "extra interview"], ["s-you", "wants a person"], ["s-done", "no, or no reply"],
];
const look = (s) => ({
  asked: ["s-asked", 0], offered: ["s-offered", 0], wants_more: ["s-pay", 1], approval: ["s-pay", 1],
  backup: ["s-backup", 2], held: ["s-held", 3], hired: ["s-held", 3], extra: ["s-extra", 4], for_you: ["s-you", 5],
}[s] || (s ? ["s-done", 6] : ["", -1]));

let state = null, open = 0, only = -1, downAt = 0, killed = false, lastSaid = null, drawn = {}, pressing = false;

async function post(path, body = {}) {
  const r = await fetch("/api/" + path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!r.ok && r.status !== 409) note((await r.text()).trim(), false, 5000);
  tick();
}
const act = (path, body) => post(path, body).catch(() => {});

// Redraw a part only when what it shows has changed, and never between press
// and release, so clicks aren't lost.
addEventListener("pointerdown", () => { pressing = true; }, true);
for (const e of ["pointerup", "pointercancel", "blur"]) addEventListener(e, () => { pressing = false; }, true);
function draw(id, data, make) {
  const key = JSON.stringify(data);
  if (drawn[id] === key || (pressing && drawn[id])) return false;
  drawn[id] = key;
  // The keyboard stays on the button it was on, if that is still there. It must
  // be the same one: another person's Hire button won't do.
  const box = $(id), at = document.activeElement, same = (n) => n.value || n.textContent + "|" + (n.closest(".place,.need,.msg") || n).textContent;
  const was = at !== box && box.contains(at) ? same(at) : "";
  box.replaceChildren(...make());
  if (was) [...box.querySelectorAll("button,a")].find((n) => same(n) === was)?.focus({ preventScroll: true });
  return true;
}
// A chat follows its newest message, unless someone has scrolled up to read.
function drawChat(id, data, make) {
  const box = $(id), fresh = !drawn[id], end = box.scrollHeight - box.scrollTop - box.clientHeight < 60, was = box.scrollTop;
  if (draw(id, data, make)) box.scrollTop = fresh || end ? 1e6 : was;
}

// When something below a chat grows, its newest message stays in view.
for (const id of ["talk", "chat"]) {
  let end = true;
  $(id).addEventListener("scroll", () => { end = $(id).scrollHeight - $(id).scrollTop - $(id).clientHeight < 60; });
  new ResizeObserver(() => { if (end && (id === "talk" || open || tab() === "group")) $(id).scrollTop = 1e6; }).observe($(id));
}

let hide;
function note(text, good, ms) {
  clearTimeout(hide);
  $("down").textContent = text[0].toUpperCase() + text.slice(1);
  $("down").className = good ? "back" : "";
  $("down").hidden = false;
  if (ms) hide = setTimeout(() => { $("down").hidden = true; }, ms);
}

const initials = (name) => name.split(" ").map((w) => w[0]).join("");
const face = (name, st) => el("span", { className: "face " + look(st)[0], textContent: initials(name), ariaHidden: "true" });
const dots = () => el("div", { className: "b arya dots", ariaLabel: "Arya is writing" }, el("i"), el("i"), el("i"));
const plural = (n, role) => role + (n === 1 ? "" : "s");
const clock = (ms) => new Date(ms).toLocaleTimeString("en-GB");

function render(s) {
  const r = s.refill[0], meta = s.meta[0], running = r && r.status === "running";
  draw("about", [s.model, s.speed, meta.starts, s.twice], () => [
    ["Agent", s.model], ["Speed", s.speed + "× real life"], ["Server started", meta.starts === 1 ? "once" : meta.starts + " times"], ["People messaged twice", s.twice],
  ].map(([k, v]) => el("div", {}, el("dt", { textContent: k }), el("dd", { textContent: v }))));
  $("cancel").disabled = !running || !s.seats.some((p) => p.status === "held");
  $("stop").hidden = !running;

  const talk = s.manager.slice().reverse(), thinking = talk.length > 0 && talk.at(-1).dir === "in";
  drawChat("talk", talk, () => talk.length ? [...talk.map((m) => el("div", { className: "b " + (m.dir === "in" ? "me" : "arya"), textContent: m.text })), ...(thinking ? [dots()] : [])]
    : [el("div", { className: "start" }, el("p", { textContent: "Someone just quit? Tell Arya." }), el("span", { textContent: "Say who left and when you need the replacements. For example:" }),
      el("button", { type: "button", textContent: example, onclick: () => hear(example) }))]);
  mode("thinking", thinking);
  const newest = s.manager.find((m) => m.dir === "out");
  if (newest && lastSaid !== null && newest.id > lastSaid) speak(newest.text);
  lastSaid = newest ? newest.id : 0;

  draw("ask", s.approvals, () => s.approvals.map((a) => el("div", { className: "need" },
    el("span", { textContent: `${a.name} would come for` }), el("b", { textContent: rupees(a.pay) }), el("q", { textContent: a.words }),
    el("div", { className: "do" },
      el("button", { className: "go", textContent: "Agree", onclick: () => act("approve", { id: a.id, pay: a.pay, yes: true }) }),
      el("button", { textContent: "No", onclick: () => act("approve", { id: a.id, pay: a.pay, yes: false }) })))));

  const known = r && r.role;
  draw("job", known ? [r.openings, r.role, r.status] : [], () => !known ? ["No open places"]
    : [`${r.openings || "?"} ${plural(r.openings, r.role)}`, ...(running ? [] : [el("span", { className: r.status, textContent: { filled: "Filled", stopped: "Stopped", asking: "Not started" }[r.status] })])]);
  draw("terms", known ? [r.area, r.shift, r.pay, r.start] : [], () => (!known ? ["When someone quits, Arya messages the people below."]
    : [r.area, r.shift, rupees(r.pay) + " a month", r.start && "from " + r.start.replace(/ \d{4}$/, "")]).filter(Boolean).map((t) => el("span", { textContent: t })));

  const words = { yes: "Waiting for your yes", open: running ? "Looking for someone" : "Not filled", offered: "Asking the next person", waiting: "Kept while you decide on pay" };
  const from = r && r.start ? r.start.replace(/ \d{4}$/, "") : "";
  const planned = r && r.status === "asking" ? Array.from({ length: r.openings }, (_, i) => ({ n: i + 1, status: "yes" })) : [];
  draw("places", [r ? 0 : s.jobs, planned.length, s.seats, s.extras, running], () => !r ? [el("h3", { textContent: "You've hired for these before. Pick one to use the same terms." }), ...s.jobs.map((j) => el("button", { type: "button", className: "place", onclick: () => { $("text").value = `I need 1 ${j.role} by Monday, same as last time`; $("text").focus(); } },
    el("b", { textContent: j.role }), el("span", { textContent: rupees(j.pay) + " a month" }), el("span", { textContent: j.shift }), el("span", { textContent: `Last time on ${j.at}` })))]
    : [...planned, ...s.seats, ...s.extras.map((x) => ({ ...x, status: "extra" }))].map((p) => el("div", { className: "place " + p.status },
    el("span", { className: "n", textContent: p.n ? `Place ${p.n}` + ({ held: ", held", hired: ", hired" }[p.status] || "") : "Extra interview, no place promised" }),
    p.name && !words[p.status] ? el("div", { className: "p" }, face(p.name, p.status), el("div", {}, el("b", { textContent: p.name }), el("small", { textContent: p.headline || "" }))) : el("b", { textContent: words[p.status] || p.name }),
    p.name && !words[p.status] ? el("div", { className: "when" }, el("span", { textContent: p.status === "hired" ? `Starts ${from}` : `Interview ${p.interview}` }), el("span", { textContent: rupees(p.pay) })) : null,
    (p.status === "held" || p.status === "extra") && running ? el("div", { className: "do" },
      el("a", { className: "btn go", textContent: "Interview room", href: "/room?conv=" + p.conv, target: "_blank" }),
      el("button", { textContent: "Hire", onclick: () => act("decide", { id: p.conv, yes: true }) }),
      el("button", { textContent: "Not this time", onclick: () => act("decide", { id: p.conv, yes: false }) })) : null)));

  // The bench keeps its buttons and only recolours them.
  const b = $("bench");
  if (!b.children.length) b.append(...s.people.map((p) => el("button", { textContent: initials(p.name), onclick: () => { const c = Number(b.children[p.id - 1].dataset.conv); if (c) show(c); } })));
  const count = groups.map(() => 0);
  s.people.forEach((p, i) => {
    const n = b.children[i], [c, g] = look(p.state);
    if (g >= 0) count[g]++;
    const cls = c + (p.conv && p.conv === open ? " on" : "") + (only >= 0 && g !== only ? " dim" : "");
    if (n.dataset.state !== p.state) {
      const first = n.dataset.state === undefined;
      n.dataset.state = p.state;
      n.className = cls + (first ? "" : " new");
    } else if (n.className.replace(" new", "") !== cls) n.className = cls;
    n.dataset.conv = p.conv || "";
    n.disabled = !p.conv;
    const label = `${p.name}, ${p.role}, ${p.km} km away` + (p.state ? `: ${p.why || p.state}` : "");
    if (n.title !== label) { n.title = label; n.setAttribute("aria-label", label); }
  });
  stops();
  if (only >= 0 && !count[only]) only = -1;
  draw("legend", [count, only], () => groups.map(([c, name], i) => count[i] ? el("button", { type: "button", ariaPressed: String(only === i), title: "Show only these", onclick: () => { only = only === i ? -1 : i; render(state); } },
    el("i", { className: c }), el("b", { textContent: count[i] }), name) : null).filter(Boolean));
  $("counts").textContent = meta.sent ? `${meta.sent} messages sent, ${meta.got} replies read` + (meta.by_model ? `, ${meta.by_model} by the model` : "") : `${s.people.length} invented people who applied before`;

  if (draw("voice", s.voices, () => s.voices.map((v) => el("option", { value: v, textContent: called[v] || v })))) {
    $("voice").hidden = !s.voices.length;
    if (s.voices.includes(saved("voice"))) $("voice").value = saved("voice");
  }
  const inGroup = s.people.filter((p) => p.conv && !["no", "cancelled", "released", "closed"].includes(p.state));
  $("private").textContent = meta.chats ? `Private chats (${meta.chats})` : "Private chats";
  if (!open && tab() === "group") group(s, inGroup, running);
  if (!open && tab() === "private") inbox(s);
  $("did").hidden = !s.events.length;
  draw("events", s.events, () => s.events.map((x) => el("li", {}, el("time", { textContent: clock(x.at) }), el("span", { textContent: x.text }))));
}

// The bench is one stop for the Tab key, or there would be forty between the
// places and the chats. The arrow keys move from one person to the next.
let stop = null;
function stops() {
  const all = [...$("bench").children];
  if (!stop || stop.disabled) stop = all.find((n) => !n.disabled) || null;
  for (const n of all) if (n.tabIndex !== (n === stop ? 0 : -1)) n.tabIndex = n === stop ? 0 : -1;
}
$("bench").addEventListener("focusin", (e) => { if (e.target !== stop) { stop = e.target; stops(); } });
$("bench").onkeydown = (e) => {
  const all = [...$("bench").children], i = all.indexOf(e.target), w = getComputedStyle($("bench")).gridTemplateColumns.split(" ").length;
  const row = (n) => Math.floor(n / w), far = (n) => Math.abs(row(n) - row(i)) * w * 2 + Math.abs(n % w - i % w);
  const pick = { ArrowLeft: [(n) => n < i, (n) => i - n], ArrowRight: [(n) => n > i, (n) => n - i], ArrowUp: [(n) => row(n) < row(i), far], ArrowDown: [(n) => row(n) > row(i), far] }[e.key];
  if (!pick || i < 0) return;
  e.preventDefault();
  const next = all.map((_, n) => n).filter((n) => !all[n].disabled && pick[0](n)).sort((a, b) => pick[1](a) - pick[1](b))[0];
  if (next !== undefined) all[next].focus();
};

const tab = () => document.querySelector("#tabs input:checked").value;

// One line a person, the newest first. Those who want the manager stay on top.
function inbox(s) {
  const reading = new Set(s.unread.map((m) => m.conv));
  draw("chat", ["private", s.inbox, [...reading]], () => s.inbox.length ? s.inbox.map((m) => el("button", { type: "button", className: "line" + (m.state === "for_you" ? " you" : ""), value: m.conv, onclick: () => show(m.conv) },
    face(m.name, m.state), el("b", { textContent: m.name }), el("em", { textContent: (groups[look(m.state)[1]] || ["", ""])[1] }),
    el("span", { className: "last", textContent: reading.has(m.conv) ? "Arya is reading their reply…" : (m.dir === "in" ? "" : m.kind === "manager" ? "You: " : "Arya: ") + m.text })))
    : [el("p", { className: "empty", textContent: "Each person Arya messages gets a private chat with her here." })]);
}

// The group: the manager, Arya and everyone she has messaged.
function group(s, people, running) {
  const posts = s.group.slice().reverse(), can = running && posts.length > 0, stands = new Map(s.people.map((p) => [p.conv, p.state]));
  drawChat("chat", ["group", posts, posts.map((m) => stands.get(m.conv)), s.group_unread], () => posts.length ? [...posts.map((m) => m.who === "them"
    ? el("div", { className: "msg" }, face(m.name, stands.get(m.conv)), el("div", { className: "b" }, el("button", { type: "button", className: "name", textContent: m.name, title: "Open their private chat", onclick: () => show(m.conv) }), m.text))
    : m.who === "manager" ? el("div", { className: "b me", textContent: m.text })
      : el("div", { className: "msg" }, el("span", { className: "face arya", textContent: "A", ariaHidden: "true" }), el("div", { className: "b arya" }, el("span", { className: "name" }, "Arya ", m.by ? el("i", { textContent: m.by }) : ""),
        m.to_name ? el("small", { className: "to", textContent: "To " + m.to_name }) : null, m.text,
        m.kind === "private" ? el("button", { type: "button", className: "toprivate", textContent: "Open private chat", onclick: () => show(m.to_conv) }) : null))),
  ...(s.group_unread.length ? [dots()] : [])]
    : [el("p", { className: "empty", textContent: "When Arya messages people, they all join you here. Anyone can ask, and anyone can answer." })]);
  const pick = $("poster"), names = people.map((p) => [p.conv, p.name]).sort((a, b) => a[1].localeCompare(b[1]));
  if (document.activeElement !== pick && drawn.poster !== JSON.stringify(names)) {
    const was = pick.value;
    drawn.poster = JSON.stringify(names);
    pick.replaceChildren(el("option", { value: 0, textContent: "You, the manager" }), ...names.map(([id, name]) => el("option", { value: id, textContent: name })));
    pick.value = names.some(([id]) => String(id) === was) ? was : "0";
  }
  const first = pick.value === "0" ? "" : pick.selectedOptions[0].textContent.split(" ")[0];
  $("line").disabled = pick.disabled = $("post").querySelector("button").disabled = !can;
  $("line").placeholder = first ? `Write to everyone as ${first}` : "Write to everyone";
  $("posthint").textContent = !can ? (posts.length ? "This group is closed." : "") : first ? `Everyone sees this. Arya takes anything personal to ${first}'s private chat.` : "";
}

// Only links to a room, in Arya's own messages, can be clicked.
const linked = (m) => m.dir !== "out" ? [m.text] : m.text.split(/(https?:\/\/[\w.:]+\/room\?k=\w+)/).filter(Boolean)
  .map((s) => /^https?:.*\/room\?k=\w+$/.test(s) ? el("a", { textContent: "Open the interview room", title: s, href: "/room" + new URL(s).search, target: "_blank" }) : s);

async function chat() {
  if (!open) return;
  const want = open, r = await fetch("/api/chat?conv=" + want);
  if (!r.ok || want !== open) return;
  const lines = await r.json(), p = state.people.find((x) => x.conv === open);
  $("who").textContent = p ? p.name : "Chat";
  $("whois").textContent = p ? `${p.role}, ${p.km} km away. ${(p.why || groups[look(p.state)[1]][1]).replace(/^./, (c) => c.toUpperCase())}` : "";
  $("face").className = "face " + look(p && p.state)[0];
  $("face").textContent = p ? initials(p.name) : "";
  const late = state.unread.filter((m) => m.conv === open && !lines.some((l) => l.key === m.id));
  drawChat("chat", [open, lines, late], () => [...lines.map((m) => el("div", { className: "b " + (m.dir !== "out" ? "" : m.kind === "manager" ? "me" : "us arya") }, ...linked(m),
    m.dir === "in" ? el("small", { textContent: `Understood as: ${m.kind.replaceAll("_", " ")} (${m.by || "rules"})` })
      : m.by ? el("small", { textContent: `Written by ${m.by}` }) : null)),
    ...late.map((m) => el("div", { className: "b", textContent: m.text })),
    ...(late.length ? [Object.assign(dots(), { className: "b us arya dots" })] : [])]);
  composer(p);
}

// The box under an open chat. It is only filled in, never rebuilt, so typing
// isn't interrupted.
let boxFor = 0;
function composer(p) {
  if (!p) return;
  const first = p.name.split(" ")[0], over = !(state.refill[0].status === "running" || p.state === "hired");
  if (boxFor !== open) {
    boxFor = open;
    $("words").value = "";
    $("them").textContent = first;
    document.querySelector(`#write [value=${p.state === "for_you" ? "you" : "them"}]`).checked = true;
    if (matchMedia("(pointer: fine)").matches) $("words").focus({ preventScroll: true }); // on a phone the keyboard would cover the chat
  }
  const you = asManager();
  $("words").disabled = $("write").querySelector("button").disabled = over;
  $("words").placeholder = you ? `Write to ${first}` : `Answer Arya as ${first}`;
  $("hint").textContent = over ? "This request is over. Start a new one to chat."
    : you ? `${first} gets your words as they are. Arya reads the next reply.`
      : p.state === "for_you" ? "Arya has left this chat to the manager, so write as the manager first."
      : `You are playing ${first} now. Try Hindi, a question or a trick.`;
}
const asManager = () => document.querySelector("#write [name=as]:checked").value === "you";
let opener = null;
function show(conv) {
  if (conv) opener = document.activeElement;
  open = conv;
  $("person").hidden = $("write").hidden = !conv;
  $("tabs").hidden = !!conv;
  $("post").hidden = !!conv || tab() !== "group";
  boxFor = 0;
  drawn.chat = null;
  $("chat").replaceChildren();
  if (state) render(state);
  if (!conv && tab() === "private") $("chat").scrollTop = 0;
  if (conv && matchMedia("(max-width: 1240px)").matches) $("right").scrollIntoView(); // the chats are further down there
  chat().catch(() => {});
}

// Back goes to where they came from, so the keyboard doesn't start again from the top.
function back() {
  const was = String(open);
  show(0);
  const line = [...document.querySelectorAll("#chat .line")].find((n) => n.value === was);
  (line || ($("bench").contains(opener) ? opener : document.querySelector("#tabs input:checked"))).focus();
}
addEventListener("keydown", (e) => { if (e.key === "Escape" && open && !e.isComposing) back(); });

let busy = false;
async function tick() {
  if (busy) return;
  busy = true;
  try {
    const r = await fetch("/api/state", { signal: AbortSignal.timeout(4000) });
    if (!r.ok) throw new Error(await r.text());
    state = await r.json();
    if (downAt) {
      const secs = ((performance.now() - downAt) / 1000).toFixed(1);
      note(`Back after ${secs} seconds, carrying on from the same point. People messaged twice: ${state.twice}.`, true, 7000);
      downAt = 0; killed = false;
      document.body.classList.remove("dead");
    }
    render(state);
    await chat();
  } catch (e) {
    if (e instanceof TypeError || e.name === "TimeoutError") {
      if (!downAt) downAt = performance.now();
      document.body.classList.add("dead");
      note(killed ? "The server is dead. Nothing is running." : "The server isn't answering.", false);
    } else note(e.message, false, 5000);
  } finally { busy = false; }
}

function hear(text) {
  if (!text.trim()) return;
  $("text").value = "";
  act("hear", { text, id: state && state.approvals[0] ? state.approvals[0].id : 0 });
}

$("say").onsubmit = (e) => { e.preventDefault(); hear($("text").value); };
$("write").onsubmit = (e) => {
  e.preventDefault();
  const text = $("words").value.trim();
  if (!text || !open) return;
  $("words").value = "";
  act("write", { id: open, text, yes: asManager() });
};
$("post").onsubmit = (e) => {
  e.preventDefault();
  const text = $("line").value.trim();
  if (!text) return;
  $("line").value = "";
  act("group", { id: Number($("poster").value), text });
};
$("poster").onchange = () => { render(state); $("line").focus(); };
$("tabs").onchange = () => show(0);
$("write").onchange = () => { chat().catch(() => {}); $("words").focus(); };
$("cancel").onclick = () => act("cancel-one");
$("kill").onclick = () => { killed = true; act("kill"); };
$("stop").onclick = () => act("stop");
$("reset").onclick = () => { if (confirm("Clear this demo and start with a fresh bench?")) { drawn = {}; only = -1; show(0); act("reset"); } };
$("back").onclick = back;

// Arya's voice is made on this Mac by the server, so nothing she says leaves
// it. If that voice isn't installed, the browser's own stands in.
const saved = (k, v) => { try { return v === undefined ? localStorage.getItem(k) : localStorage.setItem(k, v); } catch { return null; } };
const called = { af_heart: "Heart", af_bella: "Bella", af_nicole: "Nicole", bf_emma: "Emma" };
const spoken = new Audio();
let turnNo = 0;
// The words as they should be heard: "twenty-two thousand", not "22,000".
const aloud = (t) => t.replace(/₹([\d,]+)/g, (_, n) => n.replace(/,/g, "") + " rupees").replace(/(\d+) × (\w+ \w+)/g, (_, n, what) => `${n} ${what}${n === "1" ? "" : "s"}`)
  .replace(/\b(\d{1,2}):00\b/g, (_, h) => `${h % 12 || 12} ${h < 12 ? "AM" : "PM"}`).replace(/\b(\d{1,2}):30\b/g, (_, h) => `${h % 12 || 12} thirty ${h < 12 ? "AM" : "PM"}`)
  .replace(/\b(Mon|Tue|Wed|Thu|Fri|Sat|Sun) (\d{1,2}) (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)\b/g, (_, d, n, m) => `${{ Mon: "Monday", Tue: "Tuesday", Wed: "Wednesday", Thu: "Thursday", Fri: "Friday", Sat: "Saturday", Sun: "Sunday" }[d]} the ${n}${n > 3 && n < 21 ? "th" : ["th", "st", "nd", "rd"][n % 10] || "th"}`)
  .replace(/;/g, ".").replace(/https?:\S+/g, "");
function hush() { turnNo++; spoken.pause(); window.speechSynthesis?.cancel(); }

// The voice button shows what Arya is doing. While she speaks, its bars are the
// loudness of her voice, read from the sound itself.
const bars = Array.from({ length: 46 }, (_, i) => { const n = el("i"); n.style.setProperty("--i", i); n.style.setProperty("--r", ((i * 37) % 23) / 23); return n; });
$("wave").append(...bars);
const doing = { listening: false, speaking: false, thinking: false };
const says = { listening: "Listening. Tap to finish", speaking: "Arya is speaking", thinking: "Arya is thinking", idle: "Leave a voice note" };
function mode(what, on) {
  doing[what] = on;
  const now = ["listening", "speaking", "thinking"].find((k) => doing[k]) || "idle";
  if ($("mic").dataset.mode === now) return;
  $("mic").dataset.mode = now;
  if (!$("mic").disabled) $("mictext").textContent = says[now];
}
const step = 0.045; // seconds a bar
let loud = [];
function measure(wav) { // 16-bit mono, after a 44-byte header
  const v = new DataView(wav), rate = v.getUint32(24, true), size = Math.round(rate * step), out = [];
  for (let at = 44; at + size * 2 <= v.byteLength; at += size * 2) {
    let sum = 0;
    for (let k = 0; k < size; k += 4) sum += (v.getInt16(at + k * 2, true) / 32768) ** 2;
    out.push(Math.sqrt(sum / (size / 4)));
  }
  const top = Math.max(...out, 0.01);
  return out.map((x) => x / top);
}
function dance() {
  const on = !spoken.paused && !spoken.ended, now = Math.floor(spoken.currentTime / step) - bars.length + 1;
  bars.forEach((n, i) => n.style.setProperty("--h", on ? Math.max(0.1, loud[now + i] || 0).toFixed(2) : "0.1"));
  if (on) requestAnimationFrame(dance);
}
spoken.onplaying = () => { mode("speaking", true); dance(); };
spoken.onpause = spoken.onended = () => { mode("speaking", false); dance(); };
async function speak(text) {
  hush(); // the newest message, not a queue of old ones
  if (!$("aloud").checked) return;
  const mine = turnNo, words = aloud(text);
  if (state && state.voices.length) {
    try {
      const r = await fetch(`/api/voice?voice=${$("voice").value}&text=${encodeURIComponent(words)}`);
      if (!r.ok) throw new Error();
      const wav = await r.arrayBuffer();
      if (mine !== turnNo) return;
      loud = measure(wav);
      const sound = URL.createObjectURL(new Blob([wav], { type: "audio/wav" }));
      if (spoken.src) URL.revokeObjectURL(spoken.src);
      spoken.src = sound;
      return await spoken.play();
    } catch (e) { if (mine !== turnNo || e.name === "NotAllowedError") return; }
  }
  if (!window.speechSynthesis) return;
  const u = new SpeechSynthesisUtterance(words), all = speechSynthesis.getVoices();
  u.voice = (/[\u0900-\u097F]/.test(words) && all.find((v) => v.name === "Lekha")) || all.find((v) => v.name.startsWith("Samantha")) || null;
  speechSynthesis.speak(u);
}
$("aloud").checked = saved("aloud") !== "no";
$("aloud").onchange = () => { saved("aloud", $("aloud").checked ? "yes" : "no"); if (!$("aloud").checked) hush(); };
$("voice").onchange = () => { saved("voice", $("voice").value); speak("Hi, I'm Arya. Tell me who you need, and I'll fill the place."); };

const Speech = window.SpeechRecognition || window.webkitSpeechRecognition;
const mic = $("mic"), micText = $("mictext");
if (!Speech) {
  mic.disabled = true;
  micText.textContent = "Voice needs Chrome";
} else {
  let rec = null;
  mic.onclick = () => {
    if (rec) { rec.stop(); return; }
    hush(); // so she doesn't hear herself
    rec = new Speech();
    rec.lang = $("tongue").value;
    rec.interimResults = true;
    let heard = "";
    mic.setAttribute("aria-pressed", "true");
    mode("listening", true);
    rec.onresult = (e) => { heard = [...e.results].map((r) => r[0].transcript).join(""); $("text").value = heard; };
    rec.onerror = (e) => { if (e.error !== "no-speech" && e.error !== "aborted") note(e.error === "not-allowed" ? "Chrome needs permission to use the microphone." : "Voice didn't work (" + e.error + "). You can type instead.", false, 6000); };
    rec.onend = () => { rec = null; mic.setAttribute("aria-pressed", "false"); mode("listening", false); if (heard) hear(heard); };
    rec.start();
  };
}

tick();
setInterval(tick, 400);
