"use strict";
const el = (id) => document.getElementById(id);
const editor = el("editor"),
  notice = (msg) => {
    el("notice").textContent = msg;
  };
let ws,
  latest = "",
  draft = false,
  pending = "",
  lastItems = "",
  generation = 0;
function element(tag, text, cls) {
  const n = document.createElement(tag);
  if (text !== undefined) n.textContent = text;
  if (cls) n.className = cls;
  return n;
}
function url(id) {
  return "/api/files/" + encodeURIComponent(id);
}
async function content(id) {
  const r = await fetch(url(id));
  if (!r.ok) throw Error("Item is no longer available");
  return r.text();
}
async function copy(text) {
  try {
    if (!navigator.clipboard) throw Error();
    await navigator.clipboard.writeText(text);
  } catch {
    const t = element("textarea");
    t.value = text;
    document.body.append(t);
    t.select();
    const ok = document.execCommand("copy");
    t.remove();
    if (!ok) {
      editor.value = text;
      editor.focus();
      editor.select();
      notice("Text selected. Use your device’s Copy command.");
      return;
    }
  }
  notice("Copied");
}
function devices(name) {
  let known = {};
  try {
    known = JSON.parse(localStorage.getItem("devices") || "{}");
    known[location.origin] = name;
    localStorage.setItem("devices", JSON.stringify(known));
  } catch {}
  const select = el("switch");
  select.replaceChildren();
  for (const [origin, label] of Object.entries(known)) {
    if (!/^https?:\/\//.test(origin)) continue;
    const opt = element("option", label);
    opt.value = origin;
    opt.selected = origin === location.origin;
    select.append(opt);
  }
  const add = element("option", "Pair another desktop…");
  add.value = "pair";
  select.append(add);
}
el("switch").onchange = (e) => {
  if (e.target.value !== "pair") return location.assign(e.target.value);
  e.target.value = location.origin;
  el("invite").value = "";
  el("invite-error").textContent = "";
  el("pair-dialog").showModal();
};
el("open-invite").onclick = () => {
  try {
    const target = new URL(el("invite").value.trim());
    const octets = target.hostname.split(".").map(Number);
    const [a, b] = octets;
    const local =
      octets.length === 4 &&
      (a === 10 ||
        (a === 192 && b === 168) ||
        (a === 172 && b >= 16 && b <= 31) ||
        (a === 169 && b === 254));
    if (
      !local ||
      target.protocol !== "http:" ||
      target.username ||
      target.password ||
      target.pathname !== "/pair" ||
      !/^[a-f0-9]{64}$/.test(target.searchParams.get("t") || "")
    )
      throw Error();
    try {
      const known = JSON.parse(localStorage.getItem("devices") || "{}");
      known[target.origin] = target.host;
      localStorage.setItem("devices", JSON.stringify(known));
    } catch {}
    location.assign(target.href);
  } catch {
    el("invite-error").textContent =
      "Enter the complete invitation URL from the other desktop.";
  }
};
async function updateEditor(id) {
  const version = ++generation;
  try {
    const text = await content(id);
    if (version !== generation || latest !== id) return;
    if (draft) {
      pending = id;
      el("updated").hidden = false;
      return;
    }
    editor.value = text;
    el("updated").hidden = true;
  } catch (e) {
    notice(e.message);
  }
}
function render(state) {
  el("device").textContent = state.Device;
  devices(state.Device);
  const items = state.Items || [];
  if (state.Latest !== latest) {
    latest = state.Latest;
    const current = items.find((x) => x.ID === latest);
    el("preview").hidden = current?.Kind !== "image";
    pending = "";
    el("updated").hidden = true;
    if (current?.Kind === "image") {
      el("preview").src = url(current.ID);
    }
    if (current?.Kind === "text") updateEditor(current.ID);
  }
  const signature = items.map((x) => x.ID).join();
  if (signature !== lastItems || !items.length) {
    lastItems = signature;
    const list = el("recent");
    list.replaceChildren();
    if (!items.length)
      list.append(
        element("li", "Shared text and files will appear here.", "empty"),
      );
    for (const i of items) {
      const li = element("li", undefined, "row"),
        desc = element("div");
      desc.append(
        element("strong", i.Name || "Empty text", "item-name"),
        element(
          "span",
          new Date(i.Time).toLocaleTimeString([], {
            hour: "2-digit",
            minute: "2-digit",
          }) +
            " · " +
            size(i.Size),
          "meta",
        ),
      );
      li.append(desc);
      if (i.Kind === "text") {
        const btn = element("button", "Copy", "secondary");
        btn.onclick = () =>
          content(i.ID)
            .then(copy)
            .catch((e) => notice(e.message));
        li.append(btn);
      } else {
        const a = element("a", "Download", "action");
        a.href = url(i.ID);
        a.download = i.Name;
        li.append(a);
      }
      list.append(li);
    }
  }
  el("transfers").replaceChildren(
    ...(state.Transfers || []).map((p) =>
      element("li", p.Name + " · " + size(p.Bytes) + " received", "meta"),
    ),
  );
}
function connect() {
  ws = new WebSocket(
    (location.protocol === "https:" ? "wss://" : "ws://") +
      location.host +
      "/ws",
  );
  ws.onopen = () => {
    el("status").textContent = "Live";
    el("status").className = "live";
    el("send").disabled = false;
  };
  ws.onmessage = (ev) => {
    const m = JSON.parse(ev.data);
    if (m.notice) {
      notice(m.notice);
      return;
    }
    render(m);
  };
  ws.onclose = async () => {
    el("send").disabled = true;
    el("status").className = "";
    el("status").textContent = "Reconnecting";
    try {
      if ((await fetch("/", { method: "HEAD" })).status === 401) {
        el("status").textContent = "Pair again";
        notice("Scan a fresh desktop QR code to reconnect.");
        return;
      }
    } catch {}
    setTimeout(connect, 1800);
  };
}
editor.oninput = () => {
  draft = true;
};
el("updated").onclick = () => {
  draft = false;
  if (pending) updateEditor(pending);
};
el("copy").onclick = () => copy(editor.value);
el("send").onclick = () => {
  if (ws.readyState !== WebSocket.OPEN) return;
  if (new Blob([editor.value]).size > 1048576) {
    notice("Text exceeds 1 MiB.");
    return;
  }
  ws.send(JSON.stringify({ Text: editor.value }));
  draft = false;
  el("updated").hidden = true;
};
function size(n) {
  return n >= 1048576
    ? (n / 1048576).toFixed(1) + " MiB"
    : n >= 1024
      ? Math.round(n / 1024) + " KiB"
      : n + " B";
}
function upload(file) {
  return new Promise((resolve) => {
    const row = element("li", undefined, "queue-item"),
      label = element("span", file.name),
      p = element("progress");
    p.max = 100;
    p.value = 0;
    row.append(label, p);
    el("queue").append(row);
    const req = new XMLHttpRequest(),
      start = performance.now();
    req.open("POST", "/api/upload");
    req.setRequestHeader("X-File-Size", String(file.size));
    req.upload.onprogress = (e) => {
      if (e.lengthComputable) {
        p.value = Math.round((e.loaded * 100) / e.total);
        label.textContent =
          file.name +
          " · " +
          p.value +
          "% · " +
          size(e.loaded / Math.max(0.1, (performance.now() - start) / 1000)) +
          "/s";
      }
    };
    req.onloadend = () => {
      if (req.status === 201) {
        row.remove();
        notice(file.name + " received by desktop");
      } else {
        p.remove();
        label.textContent =
          file.name +
          " · " +
          (req.responseText.trim() || "Transfer interrupted");
      }
      resolve();
    };
    const data = new FormData();
    data.append("file", file);
    req.send(data);
  });
}
let queue = Promise.resolve();
function enqueue(files) {
  for (const f of files) queue = queue.then(() => upload(f));
}
el("files").onchange = (e) => {
  enqueue(e.target.files);
  e.target.value = "";
};
const drop = el("drop");
drop.ondragover = (e) => {
  e.preventDefault();
  drop.classList.add("over");
};
drop.ondragleave = () => drop.classList.remove("over");
drop.ondrop = (e) => {
  e.preventDefault();
  drop.classList.remove("over");
  enqueue(e.dataTransfer.files);
};
connect();
