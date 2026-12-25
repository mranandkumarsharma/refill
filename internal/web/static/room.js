"use strict";
const $ = (id) => document.getElementById(id);
const el = (tag, props = {}, ...kids) => {
  const n = Object.assign(document.createElement(tag), props);
  n.append(...kids.filter((k) => k !== null && k !== undefined));
  return n;
};
const rupees = (n) => "₹" + Number(n).toLocaleString("en-IN");
const short = (day) => day.replace(/ \d{4}$/, "");
const q = new URLSearchParams(location.search);
const key = q.get("k") || "", conv = Number(q.get("conv")) || 0, host = !key;

let room = null, over = false, joined = false, stream = null, others = "";
let page = "", call = "", sdp = null, pc = null, answered = "", goneAt = 0, down = false;

// One request does it all: it says who we are and brings back the room and
// the other side. If the server restarts, the next one starts it off again.
const send = (extra = {}) => fetch("/api/room", {
  method: "POST", headers: { "Content-Type": "application/json" }, keepalive: !!extra.left, signal: AbortSignal.timeout(4000),
  body: JSON.stringify({ id: conv, key, me: joined ? page : "", to: others, call, sdp, mic: on("micro"), cam: on("cam"), ...extra }),
});
const on = (id) => $(id).getAttribute("aria-pressed") === "true";

let busy = false;
async function tick() {
  if (busy || over) return;
  busy = true;
  try {
    const r = await send();
    if (r.status === 404) return close();
    if (!r.ok) throw new Error((await r.text()).trim());
    const { room: now, other } = await r.json();
    if (down) { down = false; $("down").hidden = true; }
    if (JSON.stringify(now) !== JSON.stringify(room)) { room = now; about(); }
    await meet(other);
  } catch (e) {
    // The call runs between the two browsers, so it doesn't need the server.
    down = true;
    $("down").textContent = pc && pc.connectionState === "connected" ? "The server isn't answering. Your call carries on without it." : "The server isn't answering. Trying again.";
    $("down").hidden = false;
  } finally { busy = false; status(); }
}

async function meet(o) {
  if (!joined) { others = o ? o.me : ""; return; }
  if (!o) {
    goneAt ||= Date.now();
    if (pc && Date.now() - goneAt > 3000) hang();
    return;
  }
  goneAt = 0;
  $("stage").classList.toggle("nocam", !o.cam);
  if (host && (o.me !== others || !pc || pc.connectionState === "failed")) {
    others = o.me;
    call = crypto.randomUUID();
    connect();
    for (const kind of ["audio", "video"]) if (!stream.getTracks().some((t) => t.kind === kind)) pc.addTransceiver(kind, { direction: "recvonly" });
    await pc.setLocalDescription(await pc.createOffer());
    await ready();
    sdp = pc.localDescription;
  } else if (host && o.call === call && o.sdp && pc.signalingState === "have-local-offer") {
    await pc.setRemoteDescription(o.sdp);
  } else if (!host && o.to === page && o.sdp && o.call !== answered) {
    others = o.me;
    answered = o.call;
    connect(o.sdp);
    await pc.setRemoteDescription(o.sdp);
    for (const t of stream.getTracks()) pc.addTrack(t, stream);
    await pc.setLocalDescription(await pc.createAnswer());
    await ready();
    call = o.call;
    sdp = pc.localDescription;
  }
}

function connect(offer) {
  if (pc) pc.close();
  sdp = null;
  pc = new RTCPeerConnection();
  const theirs = new MediaStream();
  pc.ontrack = (e) => { theirs.addTrack(e.track); $("them").srcObject = theirs; $("them").play().catch(() => {}); };
  pc.onconnectionstatechange = status;
  if (!offer) for (const t of stream.getTracks()) pc.addTrack(t, stream);
}

// Wait until the browser has listed the ways it can be reached.
const ready = () => new Promise((done) => {
  if (pc.iceGatheringState === "complete") return done();
  const t = setTimeout(done, 1500);
  pc.addEventListener("icegatheringstatechange", () => { if (pc && pc.iceGatheringState === "complete") { clearTimeout(t); done(); } });
});

function hang() {
  if (pc) pc.close();
  pc = null; sdp = null; call = ""; answered = ""; others = "";
  $("them").srcObject = null;
}

async function join() {
  $("join").disabled = true;
  stream = new MediaStream();
  let missing = "";
  for (const want of [{ audio: true, video: true }, { audio: true }, { video: true }]) {
    try { stream = await navigator.mediaDevices.getUserMedia(want); break; } catch (e) { missing = e.name === "NotAllowedError" ? "The browser isn't allowed to use the camera or microphone. Allow it from the icon next to the address, then leave and join again." : "No camera or microphone was found, or another app is using it."; }
  }
  const has = (k) => stream.getTracks().some((t) => t.kind === k);
  set("cam", has("video"));
  set("micro", has("audio") && host);
  set("sound", host);
  $("cam").disabled = !has("video");
  $("micro").disabled = !has("audio");
  $("tell").textContent = missing && !(has("video") && has("audio")) ? missing
    : host ? "" : "Sound is off on this side. With both sides open on one computer, it would echo.";
  $("me").srcObject = stream;
  page = crypto.randomUUID();
  joined = true;
  $("join").disabled = false;
  tick();
  status();
}

function leave() {
  if (!joined) return;
  send({ left: true }).catch(() => {});
  joined = false;
  hang();
  stream.getTracks().forEach((t) => t.stop());
  $("me").srcObject = null;
  $("tell").textContent = "";
  status();
}

function close() {
  leave();
  over = true;
  $("demo").hidden = true;
  $("title").textContent = "Interview room";
  $("side").replaceChildren(el("div", { className: "paper" }, el("h2", { textContent: "This room is closed" }),
    el("p", { textContent: host ? "This person doesn't have a place any more. You can close this tab." : "This interview isn't on any more. You can close this tab." })));
}

const words = { micro: ["Mic on", "Mic off"], cam: ["Camera on", "Camera off"], sound: ["Sound on", "Sound off"] };
function set(id, yes) {
  $(id).setAttribute("aria-pressed", yes);
  $(id).textContent = words[id][yes ? 0 : 1];
  if (id === "sound") $("them").muted = !yes;
  if (id !== "sound" && stream) for (const t of stream.getTracks()) if (t.kind === (id === "micro" ? "audio" : "video")) t.enabled = yes;
  if (id === "cam") $("me").hidden = !yes || !stream;
}

function status() {
  const live = !!pc && pc.connectionState === "connected", who = host ? room ? room.name.split(" ")[0] : "The candidate" : "The manager";
  $("stage").classList.toggle("on", live);
  if (!live) $("stage").classList.remove("nocam");
  $("them").hidden = !live;
  for (const id of ["micro", "cam", "sound", "leave"]) $(id).hidden = !joined;
  if (!joined) $("me").hidden = true;
  $("join").hidden = joined || over || !room;
  $("status").textContent = over ? "This room is closed." : !room ? "" : live ? "" : !joined ? (others ? `${who} is here, waiting for you.` : `${who} hasn't joined yet.`)
    : others ? `Connecting to ${who}…` : `Waiting for ${who} to join.`;
}

const facts = (rows) => el("dl", {}, ...rows.filter((r) => r[1]).flatMap(([k, v]) => [el("dt", { textContent: k }), el("dd", { textContent: v })]));
const part = (title, ...kids) => el("section", {}, el("h3", { textContent: title }), ...kids);

function about() {
  document.title = host ? `Interview: ${room.name}` : "Your interview";
  $("title").textContent = (host ? `Interview with ${room.name}, ${room.role}` : `Interview with the store manager, ${room.role}`) + (room.interview ? `. ${room.interview}` : "");
  $("face").textContent = host ? room.name.split(" ").map((w) => w[0]).join("") : "M";
  $("demo").hidden = !host;
  if (!host) {
    $("side").replaceChildren(el("div", { className: "paper" },
      el("div", {}, el("h2", { textContent: `Hello ${room.name.split(" ")[0]}` }), el("p", { className: "sub", textContent: room.state === "hired" ? "The manager has confirmed you for this job." : room.state === "extra" ? "The manager is seeing more people than there are places, and decides after the interviews." : "The manager decides after this interview." })),
      part("The job", facts([["Role", room.role], ["Store", room.area], ["Shift", room.shift], ["Pay", rupees(room.pay) + " a month, before deductions"], ["Starts", short(room.start)]])),
      part("Good to know", el("p", { textContent: room.details }))));
    return;
  }
  const c = room.resume;
  const decide = (yes) => async () => {
    const r = await fetch("/api/decide", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ id: conv, yes }) }).catch(() => null);
    if (r && r.ok) return tick();
    const why = r ? (await r.text()).trim() : "The server isn't answering";
    $("tell").textContent = why[0].toUpperCase() + why.slice(1) + ".";
  };
  $("side").replaceChildren(
    el("div", { className: "paper" },
      el("div", {}, el("h2", { textContent: room.name }), el("p", { className: "sub", textContent: c.headline })),
      facts([["Applied for", room.role], ["Lives in", `${room.lives}, ${room.km} km from the store`], ["Can work", c.shifts], ["Last pay", rupees(room.last_pay) + " a month"], ["Agreed pay", rupees(room.pay) + " a month"], ["Languages", c.languages.join(", ")]]),
      part("Work", ...(c.jobs || []).map((j) => el("div", { className: "job" }, el("b", { textContent: j.title }), el("span", { textContent: `${j.place}. ${j.from} to ${j.to}` }), el("p", { textContent: j.did }))), c.jobs ? null : el("p", { textContent: "No jobs yet." })),
      part("Can do", el("p", { textContent: c.skills.join(", ") })),
      part("Studied", el("p", { textContent: c.school })),
      el("p", { className: "small", textContent: "An invented person and resume, for this demo." })),
    el("div", { className: "decide" }, ...(room.undecided
      ? [el("button", { className: "go", textContent: "Hire", onclick: decide(true) }), el("button", { textContent: "Not this time", onclick: decide(false) })]
      : [el("p", { textContent: `Hired. Starts ${short(room.start)}.` })])));
}

$("join").onclick = join;
$("leave").onclick = leave;
for (const id of ["micro", "cam", "sound"]) $(id).onclick = () => { set(id, !on(id)); if (id === "sound") $("tell").textContent = ""; };
$("both").onclick = () => window.open("/room" + new URL(room.link).search, "candidate", "popup,width=560,height=820");
$("copy").onclick = async () => {
  try { await navigator.clipboard.writeText(room.link); $("copy").textContent = "Copied"; } catch { prompt("Their link", room.link); }
  setTimeout(() => { $("copy").textContent = "Copy their link"; }, 1500);
};
addEventListener("pagehide", () => { if (joined) send({ left: true }).catch(() => {}); });
if (!key && !conv) close(); else { tick(); setInterval(tick, 600); }
