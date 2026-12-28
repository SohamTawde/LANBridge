"use strict";
const $ = id => document.getElementById(id);
const api = window.go.main.Desktop;
let state = {}, filter = "all", expiry = 0, sending = false, clearBefore = 0;
let previous = "";
let pendingNames = [];

function el(tag, className, text) {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}
function toast(message) {
  const node = el("div", "toast", String(message));
  $("toast-container").replaceChildren(node);
  setTimeout(() => node.remove(), 4000);
}
function act(id, fn) {
  $(id).onclick = async () => { try { await fn(); } catch (error) { toast(error); } };
}
function modal(id, open) {
  if (id === "qr-modal" && !open) { ++qrRequest; clearCode(); }
  $(id).classList.toggle("hidden", !open);
  document.querySelector(".app-shell").inert = open;
  if (open) $(id).querySelector("button").focus();
  else $(id === "qr-modal" ? "open-qr-btn" : "open-settings-btn").focus();
}
function names(id, list, empty) {
  $(id).replaceChildren(...(list.length ? list.map(name => el("li","peer-item",name)) : [el("li","empty-state",empty)]));
}
function activity() {
  const query = $("history-search").value.trim().toLowerCase();
  const events = (state.Events || []).filter(item =>
    (filter === "all" || item.Kind.startsWith(filter === "files" ? "file" : "clipboard")) &&
    (item.Kind + " " + item.Name).toLowerCase().includes(query));
  const cards = events.map(item => {
    const card = el("article","history-card","");
    const header = el("div","history-card-top","");
    header.append(el("strong","history-kind",item.Kind),el("time","history-time",new Date(item.Time).toLocaleTimeString([], {hour:"2-digit",minute:"2-digit"})));
    card.append(header);
    if (item.Name) card.append(el("div","history-preview",item.Name));
    return card;
  });
  $("history-list").replaceChildren(...(cards.length ? cards : [el("div","empty-state",query || filter !== "all" ? "No matching activity." : "Shared items will appear here.")]));
}
let sentRows = [];
const samples = new Map();
function transferEstimate(item, now) {
  const last = samples.get(item.ID);
  if (!last || item.Bytes < last.bytes) {
    samples.set(item.ID, {time: now, bytes: item.Bytes, speed: 0});
    return "";
  }
  if (now - last.time >= 500) {
    const speed = (item.Bytes - last.bytes) * 1000 / (now - last.time);
    last.speed = speed && last.speed ? .7 * last.speed + .3 * speed : speed;
    last.time = now;
    last.bytes = item.Bytes;
  }
  if (!last.speed || item.Total <= item.Bytes) return "";
  const speed = last.speed < 1048576 ? Math.max(1, Math.round(last.speed / 1024)) + " KiB/s"
    : (last.speed / 1048576).toFixed(1) + " MiB/s";
  const seconds = Math.ceil((item.Total - item.Bytes) / last.speed);
  const eta = seconds < 60 ? seconds + "s" : seconds < 3600
    ? Math.floor(seconds / 60) + "m " + seconds % 60 + "s" : Math.floor(seconds / 3600) + "h " + Math.floor(seconds / 60) % 60 + "m";
  return speed + " · ~" + eta + " left";
}
function transfers() {
  const received = (state.Events || []).filter(e => e.Kind === "file received" && Date.parse(e.Time) > clearBefore).map(e => [e.Name, "Received"]);
  const active = state.Transfers || [];
  const ids = new Set(active.map(item => item.ID));
  for (const id of samples.keys()) if (!ids.has(id)) samples.delete(id);
  const now = performance.now();
  const activeNames = new Set(active.map(item => item.Name));
  const activeRows = active.map(item => [
    item.Name, item.Direction === "to-phone" ? "Sending to phone" : "Receiving from phone",
    item.Total > 0 ? Math.min(100, Math.floor(100 * item.Bytes / item.Total)) : null,
    transferEstimate(item, now)
  ]);
  const rows = [...activeRows, ...pendingNames.map(n => [n, "Sharing…"]), ...sentRows.filter(([n]) => !activeNames.has(n)), ...received].map(([name,status,percent,estimate]) => {
    const row = document.createElement("tr");
    const detail = el("td", "", status + (typeof percent === "number" ? " · " + percent + "%" : ""));
    if (percent !== undefined) {
      const bar = document.createElement("progress");
      bar.className = "transfer-progress";
      bar.max = 100;
      if (percent !== null) bar.value = percent;
      bar.setAttribute("aria-label", status + " " + name);
      detail.append(bar);
      if (estimate) detail.append(el("span","transfer-estimate",estimate));
    }
    row.append(el("td","",name),detail);
    return row;
  });
  $("transfer-tbody").replaceChildren(...rows);
  $("transfers-empty").classList.toggle("hidden", rows.length > 0);
  $("clear-completed-btn").disabled = !received.length && !sentRows.length;
}
function draft() {
  const length = $("clip-textarea").value.length;
  $("clip-stats").textContent = length + " chars";
  $("clip-sync-btn").disabled = $("clip-clear-btn").disabled = !length;
  $("clip-sync-btn").textContent = state.Online && state.Clipboard && !state.Paused ? "Copy & sync" : "Copy";
}
function paint() {
  const online = state.Online, active = online && state.Clipboard && !state.Paused;
  $("local-node-name").textContent = state.Name || "This desktop";
  $("clip-source-tag").textContent = "This desktop";
  $("ws-status").dataset.state = online ? "connected" : "disconnected";
  $("ws-label").textContent = online ? "Sharing on" : "Sharing off";
  document.querySelector(".node-title-row .status-dot").classList.toggle("online",online);
  $("sharing").textContent = state.Owned ? "Stop sharing" : online ? "Sharing in another session" : "Start sharing";
  $("sharing").disabled = online && !state.Owned;
  $("clip-toggle-btn").disabled = !online || !state.Clipboard;
  $("clip-toggle-btn").setAttribute("aria-checked",String(!!active));
  $("clip-toggle-btn").classList.toggle("active",!!active);
  $("clip-sync-state-label").textContent = active ? "Active" : online && state.Clipboard ? "Paused" : "Off";
  $("online-count").textContent = (state.Desktops || 0) + Number(!!state.Phone);
  const paired = [...(state.Paired || [])];
  if (state.Phone) paired.push("Phone or browser");
  $("trusted-count").textContent = paired.length;
  names("trusted-peers-list",paired,"No paired devices yet.");
  names("discovered-peers-list",state.Nearby || [],online ? "No nearby desktops found." : "Start sharing to find devices.");

  activity(); transfers(); draft();
}
async function refresh() {
  try {
    const next = await api.State();
    if (qrID && expiry > Date.now() && next.Online && next.ConnectedInvitations?.includes(qrID)) {
      pairingComplete();
    }
    const signature = JSON.stringify(next);
    if (signature !== previous) { state = next; previous = signature; paint(); }
    else if (state.Transfers?.length) transfers();
  } catch { toast("Couldn’t read sharing status."); }
}
async function poll() { await refresh(); setTimeout(poll,qrID ? 500 : 1200); }
act("sharing",async () => { $("sharing").disabled=true; try { await api.Toggle(); await refresh(); } finally { paint(); } });
act("clip-toggle-btn",async () => { await api.Pause(!state.Paused); await refresh(); });
$("clip-textarea").oninput = draft;
act("clip-sync-btn",async () => { await window.runtime.ClipboardSetText($("clip-textarea").value); toast("Copied to clipboard."); });
act("nav-bridge", () => $("clip-textarea").focus());
act("nav-history", () => $("history-search").focus());
act("nav-settings", () => $("open-settings-btn").click());
act("clip-paste-btn", async () => {
  const text = await window.runtime.ClipboardGetText();
  if (text) { $("clip-textarea").value = text; draft(); $("clip-textarea").focus(); }
  else toast("Your clipboard has no text.");
});
act("clip-clear-btn",() => { $("clip-textarea").value=""; draft(); });
async function send(paths) {
  if (!paths?.length || sending) return;
  if (!state.Online || !(state.Phone || state.Desktops)) { toast("Connect a device before sending files."); return; }
  pendingNames = paths.map(p => p.split(/[\\/]/).pop());
  sending = true; transfers();
  try { await api.Send(paths); sentRows.unshift(...pendingNames.map(name => [name,"Shared"])); }
  catch (error) { toast(error); }
  finally { sending=false; pendingNames=[]; transfers(); }
}
act("dropzone",async () => {
  if (!state.Online || !(state.Phone || state.Desktops)) { toast("Connect a device before sending files."); return; }
  await send(await api.Browse());
});
$("dropzone").onkeydown = e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); $("dropzone").click(); } };
window.runtime.OnFileDrop((_x,_y,paths) => send(paths),true);
window.runtime.EventsOn("notice",toast);
act("clear-completed-btn",() => { sentRows=[]; clearBefore=Date.now(); transfers(); });
$("history-search").oninput=activity;
for (const tab of document.querySelectorAll(".filter-tab")) tab.onclick=() => {
  filter=tab.dataset.filter;
  for (const other of document.querySelectorAll(".filter-tab")) {
    other.classList.toggle("active",other===tab); other.setAttribute("aria-selected",String(other===tab));
  }
  activity();
};
function setTheme(theme) {
  document.documentElement.dataset.theme = theme;
  localStorage.setItem("theme", theme);
  const label = theme === "dark" ? "Switch to light theme" : "Switch to dark theme";
  $("theme-toggle").setAttribute("aria-label", label);
  $("theme-toggle").title = label;
}
setTheme(localStorage.getItem("theme")==="dark" ? "dark" : "light");
act("theme-toggle",() => setTheme(document.documentElement.dataset.theme==="dark" ? "light":"dark"));
let qrRequest = 0, qrID = "", qrDismiss;
function pairingComplete() {
  const generation = ++qrRequest;
  clearCode();
  $("qr-modal-title").textContent = "Phone paired";
  $("qr-message").textContent = "Connected. You’re ready to share.";
  $("qr-success").hidden = false;
  document.querySelector(".qr-countdown-row").hidden = true;
  $("qr-close-btn").focus();
  qrDismiss = setTimeout(() => {
    if (generation === qrRequest) modal("qr-modal", false);
  }, 1450);
}
function clearCode() {
  clearTimeout(qrDismiss);
  qrID = "";
  $("qr-success").hidden = true;
  document.querySelector(".qr-countdown-row").hidden = false;
  $("qr-modal-title").textContent = "Pair phone via QR";
  expiry = 0;
  $("qr-svg-container").replaceChildren();
  $("qr-svg-container").hidden = true;
  $("qr-url-input").value = "";
  $("qr-url-input").closest("details").open = false;
  $("qr-url-input").closest("details").hidden = true;
  document.querySelector(".qr-timer-text").hidden = true;
  document.querySelector(".countdown-ring").hidden = true;
}
async function invitation(startSharing = false) {
  const request = ++qrRequest;
  clearCode();
  const btn = $("qr-refresh-btn");
  btn.disabled = true;
  btn.textContent = "Refresh";
  $("qr-message").textContent = "Preparing your pairing code…";
  try {
    let current = await api.State();
    if (request !== qrRequest) return;
    if (!current.Online && !startSharing && !current.Owned) {
      $("qr-message").textContent = "Turn on sharing to pair a phone on the same Wi-Fi.";
      btn.textContent = "Start sharing and pair";
      return;
    }
    if (!current.Online && !current.Owned) await api.Toggle();
    for (let attempt = 0; !current.Online && attempt < 30; attempt++) {
      await new Promise(resolve => setTimeout(resolve, 200));
      if (request !== qrRequest) return;
      current = await api.State();
    }
    if (!current.Online) throw new Error("Sharing couldn’t start. Check your network and try again.");
    const raw = await api.Pair();
    const value = typeof raw === "string" ? JSON.parse(raw) : raw;
    if (request !== qrRequest) return;
    const img = new Image();
    img.alt = "Scan this pairing code";
    img.src = "data:image/png;base64," + value.PNG;
    await img.decode();
    if (request !== qrRequest) return;
    qrID = value.ID || "";
    $("qr-svg-container").replaceChildren(img);
    $("qr-svg-container").hidden = false;
    $("qr-url-input").value = value.URL;
    $("qr-url-input").closest("details").hidden = false;
    document.querySelector(".qr-timer-text").hidden = false;
    document.querySelector(".countdown-ring").hidden = false;
    $("qr-message").textContent = "Scan with LANBridge on your phone using the same Wi-Fi.";
    expiry = Date.now() + 120000;
    timer();
  } catch (error) {
    if (request !== qrRequest) return;
    $("qr-message").textContent = "Couldn’t create a pairing code. Check that your desktop is connected to Wi-Fi or Ethernet and try again.";
    btn.textContent = "Try again";
  } finally {
    if (request === qrRequest) btn.disabled = false;
  }
}
function timer() {
  if (!expiry) return;
  const left=Math.max(0,Math.ceil((expiry-Date.now())/1000));
  $("qr-timer-sec").textContent=left+"s";
  $("qr-ring-progress").style.strokeDasharray="97.4";
  $("qr-ring-progress").style.strokeDashoffset=97.4*(1-left/120);
  if (!left) { clearCode(); $("qr-message").textContent = "This code expired. Refresh to get a new one."; }
}
setInterval(timer,1000);
act("open-qr-btn",async () => { modal("qr-modal",true); await invitation(); });
act("qr-refresh-btn",() => invitation(true));
act("qr-close-btn",() => modal("qr-modal",false));
act("open-settings-btn",async () => {
  const prefs=await api.Preferences();
  $("pref-name").value=prefs.Name; $("pref-folder").value=prefs.Folder; $("pref-sync").checked=prefs.Sync;
  modal("settings-modal",true);
});
act("folder-btn",async () => { const path=await api.ChooseFolder(); if(path) $("pref-folder").value=path; });
for (const id of ["settings-cancel-btn","settings-close-btn"]) act(id,() => modal("settings-modal",false));
$("settings-form").onsubmit=async e => {
  e.preventDefault();
  try { await api.Save({Name:$("pref-name").value,Folder:$("pref-folder").value,Sync:$("pref-sync").checked}); modal("settings-modal",false); toast("Preferences saved."); await refresh(); }
  catch (err) { toast(err); }
};
document.addEventListener("keydown",e => {
  if(e.key==="Escape") for(const id of ["qr-modal","settings-modal"]) if(!$(id).classList.contains("hidden")) modal(id,false);
});
act("window-minimize", () => window.runtime.WindowMinimise());
act("window-maximize", () => window.runtime.WindowToggleMaximise());
act("window-close", () => window.runtime.Quit());
poll();
act("bluetooth-files", async () => {
  const devices = await api.BluetoothDevices();
  if (!devices?.length) { toast("Pair your phone in Windows Bluetooth settings first."); return; }
  const picker = $("bluetooth-dialog");
  $("bluetooth-device").replaceChildren(...devices.map(device => {
    const option = el("option", "", device.Name);
    option.value = device.Address;
    return option;
  }));
  picker.showModal();
});
act("bluetooth-send", async () => {
  $("bluetooth-dialog").close();
  toast("Choose a file and accept it on the phone.");
  await api.SendBluetooth($("bluetooth-device").value);
});

const fileDialog = $("incoming-file-dialog");
const closeDialog = $("desktop-close-dialog");
let currentOffer = null;
let decidingFile = false;
let offerRequest = 0;

function offerSize(bytes) {
  if (bytes < 1024) return bytes + " B";
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + " KiB";
  return (bytes / (1024 * 1024)).toFixed(1) + " MiB";
}

async function showIncomingFiles() {
  const request = ++offerRequest;
  const offers = await api.IncomingFiles();
  if (request !== offerRequest || decidingFile) return;
  currentOffer = offers?.[0] || null;
  if (!currentOffer) { if (fileDialog.open) fileDialog.close(); return; }
  $("incoming-name").textContent = currentOffer.Name;
  $("incoming-size").textContent = offerSize(currentOffer.Size);
  if (!fileDialog.open) {
    if (closeDialog.open) closeDialog.close();
    fileDialog.showModal();
    $("incoming-decline").focus();
  }
}

async function decideFile(accepted) {
  if (!currentOffer || decidingFile) return;
  decidingFile = true;
  const id = currentOffer.ID;
  try {
    await api.DecideFile(id, accepted);
    if (!matchMedia("(prefers-reduced-motion: reduce)").matches) {
      fileDialog.classList.add("decision-leave");
      await new Promise(resolve => setTimeout(resolve, 155));
    }
  } finally {
    fileDialog.classList.remove("decision-leave");
    if (fileDialog.open) fileDialog.close();
    decidingFile = false;
    await showIncomingFiles();
  }
}

act("incoming-accept", () => decideFile(true));
act("incoming-decline", () => decideFile(false));
fileDialog.oncancel = event => {
  event.preventDefault();
  decideFile(false).catch(toast);
};
act("desktop-close-cancel", () => closeDialog.close());
act("desktop-hide", async () => { await api.HideToTray(); closeDialog.close(); });
act("desktop-quit", () => api.QuitDesktop());
window.runtime.EventsOn("incoming-files", () => showIncomingFiles().catch(toast));
window.runtime.EventsOn("close-choice", () => {
  if (!closeDialog.open && !fileDialog.open) {
    closeDialog.showModal();
    $("desktop-close-cancel").focus();
  }
});

showIncomingFiles().catch(toast);
