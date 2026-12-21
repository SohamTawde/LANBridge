(() => {
  'use strict';

  const MAX_HISTORY = 25;
  const BACKOFF_MIN_MS = 500;
  const BACKOFF_MAX_MS = 5000;
  const offline = location.hostname === 'mobile.lanbridge.invalid';

  const ICON_CHECK =
    '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="20 6 9 17 4 12"/></svg>';
  const ICON_CROSS =
    '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>';

  // State
  const state = {
    ws: null,
    reconnectDelay: BACKOFF_MIN_MS,
    reconnectTimer: null,
    status: 'reconnecting',
    device: null,
    peers: [],
    selectedPeerId: null,
    history: [],
    filter: 'all',
    searchQuery: '',
    latestClip: null,
    uploads: new Map(),
    activeView: 'bridge',
  };

  // DOM Elements
  const el = {
    targetBadge: document.getElementById('targetBadge'),
    targetDeviceName: document.getElementById('targetDeviceName'),
    targetOsIcon: document.getElementById('targetOsIcon'),
    connPill: document.getElementById('connPill'),
    connLabel: document.getElementById('connLabel'),

    pillNav: document.getElementById('pillNav'),
    navItems: Array.from(document.querySelectorAll('.pill-nav__item')),
    navQueueBadge: document.getElementById('navQueueBadge'),
    viewPanels: Array.from(document.querySelectorAll('.view-panel')),

    clipMeta: document.getElementById('clipMeta'),
    clipTextarea: document.getElementById('clipTextarea'),
    clipImageCard: document.getElementById('clipImageCard'),
    clipImagePreview: document.getElementById('clipImagePreview'),
    clipImageDims: document.getElementById('clipImageDims'),
    clipImageDownload: document.getElementById('clipImageDownload'),

    pasteBtn: document.getElementById('pasteBtn'),
    clearBtn: document.getElementById('clearBtn'),
    copyToPhoneBtn: document.getElementById('copyToPhoneBtn'),
    pushToPcBtn: document.getElementById('pushToPcBtn'),

    dropzone: document.getElementById('dropzone'),
    fileInput: document.getElementById('fileInput'),
    uploadQueue: document.getElementById('uploadQueue'),
    queueCount: document.getElementById('queueCount'),
    queueEmptyPanel: document.getElementById('queueEmptyPanel'),

    historyCount: document.getElementById('historyCount'),
    historySearch: document.getElementById('historySearch'),
    filterTabs: Array.from(document.querySelectorAll('.filter-tab')),
    historyEmpty: document.getElementById('historyEmpty'),
    historyList: document.getElementById('historyList'),

    devicesBackdrop: document.getElementById('devicesBackdrop'),
    devicesSheetCount: document.getElementById('devicesSheetCount'),
    deviceList: document.getElementById('deviceList'),
    closeDevicesBtn: document.getElementById('closeDevicesBtn'),

    toastContainer: document.getElementById('toastContainer'),
  };

  // =========================================================================
  // Utilities
  // =========================================================================

  function showToast(message, variant = 'info') {
    const toast = document.createElement('div');
    toast.className = `toast toast--${variant}`;
    toast.textContent = message;
    el.toastContainer.appendChild(toast);

    setTimeout(() => {
      toast.classList.add('is-leaving');
      setTimeout(() => toast.remove(), 200);
    }, 2400);
  }

  function formatBytes(bytes) {
    if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
    if (bytes < 1024) return `${bytes} B`;
    const units = ['KB', 'MB', 'GB', 'TB'];
    let value = bytes / 1024;
    let idx = 0;
    while (value >= 1024 && idx < units.length - 1) {
      value /= 1024;
      idx += 1;
    }
    return `${value >= 10 ? value.toFixed(1) : value.toFixed(2)} ${units[idx]}`;
  }

  function formatSpeed(bytesPerSec) {
    if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) return '0.0 MB/s';
    const mbps = bytesPerSec / (1024 * 1024);
    if (mbps >= 0.1) return `${mbps.toFixed(1)} MB/s`;
    return `${(bytesPerSec / 1024).toFixed(0)} KB/s`;
  }

  function formatTime(tsMs) {
    if (!tsMs) return '';
    const diffSec = Math.max(0, Math.floor((Date.now() - tsMs) / 1000));
    if (diffSec < 10) return 'Just now';
    if (diffSec < 60) return `${diffSec}s ago`;
    const diffMin = Math.floor(diffSec / 60);
    if (diffMin < 60) return `${diffMin}m ago`;
    const d = new Date(tsMs);
    return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  }

  function getFileBadge(fileName) {
    if (!fileName || !fileName.includes('.')) return 'FILE';
    const ext = fileName.split('.').pop().trim().toUpperCase();
    return ext.slice(0, 5) || 'FILE';
  }

  function getItemKind(item) {
    if (item.file_name || item.kind === 'file') return 'file';
    if (item.kind === 'image') return 'image';
    return 'text';
  }

  function autoResizeTextarea() {
    const ta = el.clipTextarea;
    ta.style.height = 'auto';
    ta.style.height = `${Math.min(Math.max(ta.scrollHeight, 76), 320)}px`;
  }

  function getOsIconSvg(osName) {
    const os = String(osName || '').toLowerCase();
    if (os.includes('mac') || os.includes('darwin')) {
      return '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 3a3 3 0 0 0-3 3v12a3 3 0 0 0 3 3 3 3 0 0 0 3-3 3 3 0 0 0-3-3H6a3 3 0 0 0-3 3 3 3 0 0 0 3 3 3 3 0 0 0 3-3V6a3 3 0 0 0-3-3 3 3 0 0 0-3 3 3 3 0 0 0 3 3h12a3 3 0 0 0 3-3 3 3 0 0 0-3-3z"/></svg>';
    }
    if (os.includes('win')) {
      return '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="8" height="8" rx="1"/><rect x="13" y="3" width="8" height="8" rx="1"/><rect x="3" y="13" width="8" height="8" rx="1"/><rect x="13" y="13" width="8" height="8" rx="1"/></svg>';
    }
    if (os.includes('linux')) {
      return '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="4 17 10 11 4 5"/><line x1="12" y1="19" x2="20" y2="19"/></svg>';
    }
    return '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="20" height="14" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/></svg>';
  }

  function switchView(viewName) {
    state.activeView = viewName;
    const navMap = { bridge: '0', queue: '1', history: '2' };
    el.pillNav.setAttribute('data-active-index', navMap[viewName] || '0');

    el.navItems.forEach((btn) => {
      btn.classList.toggle('is-active', btn.dataset.nav === viewName);
    });

    el.viewPanels.forEach((panel) => {
      panel.hidden = panel.dataset.view !== viewName;
    });
  }

  let nativeActive = 0;
  function updateQueueIndicators() {
    const activeCount = state.uploads.size + nativeActive;
    const totalRows = el.uploadQueue.children.length + document.getElementById("native-upload-queue").children.length;
    el.queueCount.textContent = `${activeCount} active`;
    el.queueEmptyPanel.hidden = totalRows > 0;
    document.getElementById('clearFinished').hidden = totalRows <= activeCount;
    if (activeCount > 0) {
      el.navQueueBadge.textContent = String(activeCount);
      el.navQueueBadge.hidden = false;
    } else {
      el.navQueueBadge.hidden = true;
    }
  }

  // =========================================================================
  // Clipboard Helpers (with Safari/Chrome permission fallbacks)
  // =========================================================================

  async function copyTextToPhone(text) {
    if (!text) {
      showToast('Nothing to copy', 'error');
      return false;
    }

    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      try {
        await navigator.clipboard.writeText(text);
        showToast('Copied!', 'success');
        return true;
      } catch (_) {
        // Fall through
      }
    }

    try {
      const helper = document.createElement('textarea');
      helper.value = text;
      helper.setAttribute('readonly', '');
      helper.style.position = 'fixed';
      helper.style.top = '-9999px';
      helper.style.left = '-9999px';
      document.body.appendChild(helper);
      helper.focus();
      helper.select();
      helper.setSelectionRange(0, helper.value.length);
      const ok = document.execCommand('copy');
      document.body.removeChild(helper);

      if (ok) {
        showToast('Copied!', 'success');
        return true;
      }
    } catch (_) {
      // Blocked
    }

    showToast('Copy blocked — tap text and copy manually', 'error');
    return false;
  }

  async function pasteFromPhone() {
    if (!navigator.clipboard || typeof navigator.clipboard.readText !== 'function') {
      showToast('Paste blocked — tap the box and paste manually', 'error');
      el.clipTextarea.focus();
      return;
    }

    try {
      const text = await navigator.clipboard.readText();
      if (!text) {
        showToast('Phone clipboard is empty', 'info');
        return;
      }
      el.clipTextarea.value = text;
      autoResizeTextarea();
      el.clipImageCard.hidden = true;
      dirty = true; el.clipMeta.textContent = 'Pasted from phone';
      showToast('Pasted from phone', 'success');
    } catch (_) {
      showToast('Clipboard permission denied — paste manually', 'error');
      el.clipTextarea.focus();
    }
  }

  // =========================================================================
  // Connected Devices Manager
  // =========================================================================

  function getDeviceList() {
    const peers = Array.isArray(state.peers) ? [...state.peers] : [];
    if (peers.length === 0 && state.device) {
      peers.push(state.device);
    }
    return peers;
  }

  function renderTargetDevice() {
    const peers = getDeviceList();
    const activePeer =
      peers.find((p) => (p.id || p.name) === state.selectedPeerId) ||
      peers[0] ||
      null;

    if (activePeer && (activePeer.name || activePeer.hostname)) {
      const name = activePeer.name || activePeer.hostname;
      el.targetDeviceName.textContent = name;
      el.targetOsIcon.innerHTML = getOsIconSvg(activePeer.os || name);
    } else {
      el.targetDeviceName.textContent = 'No desktop';
      el.targetOsIcon.innerHTML = getOsIconSvg('');
    }

    renderDevicesSheet();
  }

  function renderDevicesSheet() {
    const peers = getDeviceList();
    el.devicesSheetCount.textContent = `${peers.length} online`;
    el.deviceList.innerHTML = '';

    if (peers.length === 0) {
      const li = document.createElement('li');
      li.className = 'empty-state';
      li.textContent = 'No desktop peers connected on this LAN.';
      el.deviceList.appendChild(li);
      return;
    }

    const activeId =
      state.selectedPeerId ||
      (peers[0] && (peers[0].id || peers[0].name));

    peers.forEach((peer) => {
      const peerId = peer.id || peer.name;
      const peerName = peer.name || peer.hostname || peerId;
      const isActive = peerId === activeId;

      const li = document.createElement('li');
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = `device-row${isActive ? ' is-active' : ''}`;

      const left = document.createElement('div');
      left.className = 'device-row__left';

      const icon = document.createElement('span');
      icon.className = 'device-row__icon';
      icon.innerHTML = getOsIconSvg(peer.os || peerName);

      const info = document.createElement('div');
      info.className = 'device-row__info';

      const nameEl = document.createElement('span');
      nameEl.className = 'device-row__name';
      nameEl.textContent = peerName;

      const metaEl = document.createElement('span');
      metaEl.className = 'device-row__meta';
      const osLabel = peer.os || 'Desktop';
      metaEl.textContent = peer.ip ? `${osLabel} · ${peer.ip}` : osLabel;

      info.append(nameEl, metaEl);
      left.append(icon, info);

      const status = document.createElement('span');
      status.className = 'device-row__status';
      if (isActive) {
        status.innerHTML = '<span class="device-row__dot" aria-hidden="true"></span>Active';
      } else {
        status.textContent = 'Select';
      }

      btn.append(left, status);
      btn.addEventListener('click', () => {
        state.selectedPeerId = peerId;
        renderTargetDevice();
        closeDevicesSheet();
        showToast(`Target set to ${peerName}`, 'info');
      });

      li.appendChild(btn);
      el.deviceList.appendChild(li);
    });
  }

  function openDevicesSheet() {
    renderDevicesSheet();
    el.devicesBackdrop.hidden = false;
    el.targetBadge.setAttribute('aria-expanded', 'true');
  }

  function closeDevicesSheet() {
    el.devicesBackdrop.hidden = true;
    el.targetBadge.setAttribute('aria-expanded', 'false');
  }

  // =========================================================================
  // UI Rendering
  // =========================================================================

  function setConnectionStatus(status) {
    state.status = status;
    el.fileInput.disabled = status !== 'connected';
    el.pushToPcBtn.disabled = status !== 'connected';
    el.connPill.className = `conn-pill conn-pill--${status}`;
    if (status === 'connected') {
      el.connLabel.textContent = 'Connected';
    } else if (status === 'reconnecting') {
      el.connLabel.textContent = 'Reconnecting…';
    } else {
      el.connLabel.textContent = 'Disconnected';
    }
  }

  function renderLatestClip(item) {
    if (!item) return;
    state.latestClip = item;

    if (item.kind === 'image' && item.image_url) {
      el.clipTextarea.value = item.text || '';
      autoResizeTextarea();
      el.clipImagePreview.src = item.image_url;
      el.clipImageDownload.href = item.image_url;
      el.clipImageDims.textContent = item.size_bytes ? formatBytes(item.size_bytes) : 'Loading…';
      el.clipImagePreview.onload = () => {
        const dims = `${el.clipImagePreview.naturalWidth}×${el.clipImagePreview.naturalHeight}`;
        el.clipImageDims.textContent = item.size_bytes
          ? `${dims} · ${formatBytes(item.size_bytes)}`
          : dims;
      };
      el.clipImageCard.hidden = false;
      el.clipMeta.textContent = item.source ? `Image · ${item.source}` : 'Image synced';
    } else {
      el.clipImageCard.hidden = true;
      el.clipTextarea.value = item.text || '';
      autoResizeTextarea();
      const sourceText = item.source ? `${item.source}` : 'Synced';
      const timeText = item.timestamp_ms ? ` · ${formatTime(item.timestamp_ms)}` : '';
      el.clipMeta.textContent = `${sourceText}${timeText}`;
    }
  }


  function getFilteredHistory() {
    const q = state.searchQuery.trim().toLowerCase();
    return state.history.slice(0, MAX_HISTORY).filter((item) => {
      const kind = getItemKind(item);
      if (state.filter !== 'all' && kind !== state.filter) {
        return false;
      }
      if (!q) return true;
      const haystack = [item.text || '', item.file_name || '', item.source || '']
        .join(' ')
        .toLowerCase();
      return haystack.includes(q);
    });
  }

  function renderHistory() {
    const total = state.history.length;
    const items = getFilteredHistory();

    if (state.filter === 'all' && !state.searchQuery.trim()) {
      el.historyCount.textContent = `${total} ${total === 1 ? 'item' : 'items'}`;
    } else {
      el.historyCount.textContent = `${items.length} of ${total}`;
    }

    if (items.length === 0) {
      el.historyEmpty.hidden = false;
      el.historyEmpty.textContent =
        total === 0
          ? 'Nothing synced yet. Clipboard & files from PC appear here.'
          : 'No matching items for the current filter.';
      el.historyList.hidden = true;
      el.historyList.innerHTML = '';
      return;
    }

    el.historyEmpty.hidden = true;
    el.historyList.hidden = false;
    el.historyList.innerHTML = '';

    const fragment = document.createDocumentFragment();

    items.forEach((item) => {
      const li = document.createElement('li');
      li.className = 'history-item';

      const body = document.createElement('div');
      body.className = 'history-item__body';

      const kind = getItemKind(item);

      if (kind === 'file') {
        const fileRow = document.createElement('div');
        fileRow.className = 'history-item__file-row';

        const typeBadge = document.createElement('span');
        typeBadge.className = 'badge';
        typeBadge.textContent = getFileBadge(item.file_name);

        const nameSpan = document.createElement('span');
        nameSpan.className = 'history-item__filename';
        nameSpan.textContent = item.file_name;

        fileRow.append(typeBadge, nameSpan);
        body.appendChild(fileRow);
      } else if (kind === 'image') {
        const imgRow = document.createElement('div');
        imgRow.className = 'history-item__file-row';

        const imgBadge = document.createElement('span');
        imgBadge.className = 'badge';
        imgBadge.textContent = 'IMG';

        const labelSpan = document.createElement('span');
        labelSpan.className = 'history-item__filename';
        labelSpan.textContent = item.text || 'Clipboard Image';

        imgRow.append(imgBadge, labelSpan);
        body.appendChild(imgRow);
      } else {
        const preview = document.createElement('p');
        preview.className = 'history-item__preview';
        preview.textContent = item.text || '';
        body.appendChild(preview);
      }

      const meta = document.createElement('div');
      meta.className = 'history-item__meta';

      if (kind === 'file' && Number.isFinite(item.size_bytes)) {
        const sizeSpan = document.createElement('span');
        sizeSpan.textContent = formatBytes(item.size_bytes);
        meta.appendChild(sizeSpan);
      }

      if (item.source) {
        const srcSpan = document.createElement('span');
        srcSpan.textContent = item.source;
        meta.appendChild(srcSpan);
      }

      if (item.timestamp_ms) {
        const timeSpan = document.createElement('span');
        timeSpan.textContent = formatTime(item.timestamp_ms);
        meta.appendChild(timeSpan);
      }

      body.appendChild(meta);

      if (kind === 'file' && item.status === 'failed') {
        const errGlyph = document.createElement('span');
        errGlyph.className = 'status-glyph status-glyph--err';
        errGlyph.setAttribute('aria-label', 'Transfer failed');
        errGlyph.innerHTML = ICON_CROSS;
        li.append(body, errGlyph);
      } else if (kind === 'file' && item.direction === 'sent') {
        const okGlyph = document.createElement('span');
        okGlyph.className = 'status-glyph status-glyph--ok';
        okGlyph.setAttribute('aria-label', 'Sent');
        okGlyph.innerHTML = ICON_CHECK;
        li.append(body, okGlyph);
      } else if (kind === 'file') {
        const downloadLink = document.createElement('a');
        downloadLink.className = 'history-item__action';
        downloadLink.href = `/api/files/${encodeURIComponent(item.id)}`;
        downloadLink.setAttribute('download', item.file_name || '');
        downloadLink.textContent = 'Get';
        li.append(body, downloadLink);
      } else if (kind === 'image' && item.image_url) {
        const downloadLink = document.createElement('a');
        downloadLink.className = 'history-item__action';
        downloadLink.href = item.image_url;
        downloadLink.setAttribute('download', '');
        downloadLink.textContent = 'Save';
        li.append(body, downloadLink);
      } else {
        const copyBtn = document.createElement('button');
        copyBtn.type = 'button';
        copyBtn.className = 'history-item__action';
        copyBtn.textContent = 'Copy';
        copyBtn.addEventListener('click', () => readClip(item.id).then(copyTextToPhone).catch(e => showToast(e.message, 'error')));
        li.append(body, copyBtn);
      }

      fragment.appendChild(li);
    });

    el.historyList.appendChild(fragment);
  }

  // =========================================================================
  // WebSocket Connection & Exponential Backoff
  // =========================================================================

  const loadClip = document.getElementById('loadClip');
  let dirty = false, latestId = '', pendingClip = null;
  const fileUrl = id => '/api/files/' + encodeURIComponent(id);
  async function readClip(id) {
    const res = await fetch(fileUrl(id));
    if (!res.ok) throw Error('Clipboard item is no longer available.');
    return res.text();
  }
  async function loadLatest() {
    const item = pendingClip;
    if (!item) return;
    dirty = false;
    try {
      const text = item.kind === 'text' ? await readClip(item.id) : '';
      if (pendingClip !== item || dirty) {loadClip.hidden = false; return;}
      renderLatestClip({...item,text});
      loadClip.hidden = true;
    } catch (e) { showToast(e.message, 'error'); }
  }
  loadClip.onclick = loadLatest;
  const wifiOffer = document.getElementById('wifi-offer');
  const wifiAccept = document.getElementById('wifi-offer-accept');
  const wifiDecline = document.getElementById('wifi-offer-decline');
  let knownFiles = null;
  let wifiOffers = [];
  let dismissingOffer = false;

  function showWifiOffer() {
    const item = wifiOffers[0];
    if (!item || wifiOffer.open) return;
    document.getElementById('wifi-offer-name').textContent = item.file_name;
    document.getElementById('wifi-offer-size').textContent = formatBytes(item.size_bytes);
    wifiAccept.href = fileUrl(item.id);
    wifiAccept.download = item.file_name;
    wifiOffer.showModal();
    wifiDecline.focus();
  }

  function updateWifiOffers(history) {
    const files = history.filter(item => item.kind === 'file' && item.direction === 'received');
    const current = new Set(files.map(file => file.id));
    if (knownFiles) {
      wifiOffers.push(...files.filter(file => !knownFiles.has(file.id)).reverse());
    }
    knownFiles = current;
    showWifiOffer();
  }

  function closeWifiOffer() {
    if (dismissingOffer) return;
    dismissingOffer = true;
    wifiOffer.classList.add('wifi-offer-leave');
    const delay = matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 150;
    setTimeout(() => {
      wifiOffer.close();
      wifiOffer.classList.remove('wifi-offer-leave');
      wifiOffers.shift();
      dismissingOffer = false;
      showWifiOffer();
    }, delay);
  }
  wifiAccept.addEventListener('click', event => {
    if (dismissingOffer) { event.preventDefault(); return; }
    closeWifiOffer();
  });
  wifiDecline.addEventListener('click', closeWifiOffer);
  wifiOffer.addEventListener('cancel', event => {
    event.preventDefault();
    closeWifiOffer();
  });

  function connectWebSocket() {


    if (state.reconnectTimer) {
      clearTimeout(state.reconnectTimer);
      state.reconnectTimer = null;
    }

    setConnectionStatus('reconnecting');

    let ws;
    try {
      ws = new EventTarget();
      ws.readyState = WebSocket.CONNECTING;
      ws.send = text => DesktopSocket.send(text);
      window.desktopEvent = (type, data) => {
        if (type === 'open') ws.readyState = WebSocket.OPEN;
        if (type === 'close') ws.readyState = WebSocket.CLOSED;
        ws.dispatchEvent(new MessageEvent(type, {data}));
      };
      DesktopSocket.connect();
    } catch (_) {
      scheduleReconnect();
      return;
    }

    state.ws = ws;

    ws.addEventListener('open', () => {
      state.reconnectDelay = BACKOFF_MIN_MS;
      setConnectionStatus('connected');
    });

    ws.addEventListener('message', (event) => {
      let msg;
      try {
        msg = JSON.parse(event.data);
      } catch (_) {
        return;
      }

      if (msg.notice) { el.clipMeta.textContent = msg.notice; showToast(msg.notice, 'info'); return; }
      if (!msg.Device) return;
      state.device = {id: location.origin, name: msg.Device};
      renderTargetDevice();
      state.history = (msg.Items || []).map(i => ({
        id:i.ID, kind:i.Kind, file_name:i.Kind === "file" ? i.Name : undefined, text:i.Name, size_bytes:i.Size,
        direction:i.Direction === 'to-desktop' ? 'sent' : i.Direction === 'to-phone' ? 'received' : undefined,
        timestamp_ms:Date.parse(i.Time), image_url:i.Kind === 'image' ? fileUrl(i.ID) : undefined
      }));
      renderHistory();
      updateWifiOffers(state.history);
      const item = state.history.find(i => i.id === msg.Latest);
      if (item && item.id !== latestId) {
        latestId = item.id;
        pendingClip = item;
        if (dirty) loadClip.hidden = false;
        else loadLatest();
      }
    });
    ws.addEventListener('close', async (event) => {
      if (state.ws === ws) {
        state.ws = null;
        try {
          if (event.data === "pair" || (await fetch("/", {method:"HEAD"})).status === 401) {
            setConnectionStatus("disconnected");
            document.getElementById("pairPrompt").hidden = false;
            return;
          }
        } catch (_) {}
      }
      scheduleReconnect();
    });

    ws.addEventListener('error', () => {
      setConnectionStatus('disconnected');
    });
  }

  function scheduleReconnect() {
    if (state.reconnectTimer) return;
    setConnectionStatus('reconnecting');
    const delay = state.reconnectDelay;
    state.reconnectDelay = Math.min(state.reconnectDelay * 2, BACKOFF_MAX_MS);
    state.reconnectTimer = setTimeout(() => {
      state.reconnectTimer = null;
      connectWebSocket();
    }, delay);
  }

  document.getElementById('clearFinished').onclick = event => {
    el.uploadQueue.querySelectorAll('.upload-item--done, .upload-item--error').forEach(row => row.remove());
    if (document.getElementById('native-upload-queue').children.length === nativeActive) event.preventDefault();
    updateQueueIndicators();
  };

  window.renderNativeUploads = rows => {
    const queue = document.getElementById("native-upload-queue");
    nativeActive = rows.filter(row => row.active).length;
    queue.replaceChildren(...rows.slice().reverse().map(row => {
      const item = document.createElement("li");
      item.className = "upload-item";
      const name = document.createElement("strong");
      name.className = "upload-item__name";
      name.textContent = row.name;
      const detail = document.createElement("p");
      detail.className = "upload-item__meta";
      detail.textContent = row.detail + (row.active && row.percent >= 0 ? " · " + row.percent + "%" : "");
      item.append(name, detail);
      if (row.active) {
        const progress = document.createElement("progress");
        progress.max = 100;
        if (row.percent >= 0) progress.value = row.percent;
        progress.setAttribute("aria-label", row.detail + " " + row.name);
        item.append(progress);
      }
      return item;
    }));
    updateQueueIndicators();
  };
  window.showNativeQueue = () => switchView("queue");

  document.getElementById("disconnect-desktop").hidden = offline;

  function pushClipboardToPc() {
    const text = el.clipTextarea.value;
    if (!text.trim()) {
      showToast('Enter or paste text first', 'error');
      return;
    }

    if (!state.ws || state.ws.readyState !== WebSocket.OPEN) {
      showToast('Not connected to desktop', 'error');
      return;
    }

    if (new Blob([text]).size > 1048576) {
      showToast('Text is too large to send.', 'error');
      return;
    }
    state.ws.send(JSON.stringify({Text: text}));
    dirty = false;
    el.clipMeta.textContent = 'Sending…';

  }

  // =========================================================================
  // Instant File Transfer (XHR Multipart Streaming + Live Progress)
  // =========================================================================

  function uploadFile(file) {
    const uploadId = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;

    const li = document.createElement('li');
    li.className = 'upload-item';
    li.innerHTML = `
      <div class="upload-item__top">
        <div class="upload-item__info">
          <span class="upload-item__name"></span>
          <span class="upload-item__meta">Starting…</span>
        </div>
        <button type="button" class="upload-item__cancel" aria-label="Cancel upload">
          ${ICON_CROSS}
        </button>
      </div>
      <div class="progress-track">
        <div class="progress-fill"></div>
      </div>
    `;

    const nameEl = li.querySelector('.upload-item__name');
    const metaEl = li.querySelector('.upload-item__meta');
    const cancelBtn = li.querySelector('.upload-item__cancel');
    const fillEl = li.querySelector('.progress-fill');

    nameEl.textContent = file.name;
    metaEl.textContent = `${formatBytes(file.size)} · 0%`;
    el.uploadQueue.prepend(li);

    const xhr = new XMLHttpRequest();
    const formData = new FormData();
    formData.append('file', file);


    let lastLoaded = 0;
    let lastTime = performance.now();

    xhr.upload.onprogress = (event) => {
      if (!event.lengthComputable) return;
      const now = performance.now();
      const dt = (now - lastTime) / 1000;
      const dBytes = event.loaded - lastLoaded;
      const speed = dt > 0.15 ? dBytes / dt : 0;

      if (dt > 0.15) {
        lastLoaded = event.loaded;
        lastTime = now;
      }

      const pct = Math.min(100, Math.round((event.loaded / event.total) * 100));
      fillEl.style.width = `${pct}%`;
      const speedText = speed > 0 ? ` · ${formatSpeed(speed)}` : '';
      metaEl.textContent = `${formatBytes(file.size)} · ${pct}%${speedText}`;
    };

    xhr.onload = () => {
      state.uploads.delete(uploadId);
      if (xhr.status >= 200 && xhr.status < 300) {
        li.classList.add('upload-item--done');
        fillEl.style.width = '100%';
        metaEl.textContent = `${formatBytes(file.size)}`;
        const okGlyph = document.createElement('span');
        okGlyph.className = 'status-glyph status-glyph--ok';
        okGlyph.setAttribute('aria-label', 'Sent');
        okGlyph.innerHTML = ICON_CHECK;
        cancelBtn.replaceWith(okGlyph);

        showToast(`Sent ${file.name}`, 'success');
      } else {
        li.classList.add('upload-item--error');
        metaEl.textContent = `${formatBytes(file.size)} · ${xhr.status}`;
        const errGlyph = document.createElement('span');
        errGlyph.className = 'status-glyph status-glyph--err';
        errGlyph.setAttribute('aria-label', 'Failed');
        errGlyph.innerHTML = ICON_CROSS;
        cancelBtn.replaceWith(errGlyph);

        showToast(`Upload failed: ${file.name}`, 'error');
      }
      updateQueueIndicators();
    };

    xhr.onerror = () => {
      state.uploads.delete(uploadId);
      li.classList.add('upload-item--error');
      metaEl.textContent = `${formatBytes(file.size)} · Error`;
      const errGlyph = document.createElement('span');
      errGlyph.className = 'status-glyph status-glyph--err';
      errGlyph.setAttribute('aria-label', 'Failed');
      errGlyph.innerHTML = ICON_CROSS;
      cancelBtn.replaceWith(errGlyph);
      updateQueueIndicators();
      showToast(`Network error uploading ${file.name}`, 'error');
    };

    xhr.onabort = () => {
      state.uploads.delete(uploadId);
      li.remove();
      updateQueueIndicators();
      showToast(`Cancelled ${file.name}`, 'info');
    };

    cancelBtn.addEventListener('click', () => {
      xhr.abort();
    });

    state.uploads.set(uploadId, xhr);
    updateQueueIndicators();
    switchView('queue');
    xhr.open('POST', '/api/upload', true);
    xhr.setRequestHeader('X-File-Size', String(file.size));
    xhr.send(formData);
  }

  function handleFiles(fileList) {
    if (!fileList || fileList.length === 0) return;
    Array.from(fileList).forEach(uploadFile);
  }

  // =========================================================================
// Event Bindings
  // =========================================================================

  el.navItems.forEach((btn) => {
    btn.addEventListener('click', () => {
      switchView(btn.dataset.nav || 'bridge');
    });
  });

  el.clipTextarea.addEventListener('input', () => {dirty = true; autoResizeTextarea();});
  el.copyToPhoneBtn.addEventListener('click', () => copyTextToPhone(el.clipTextarea.value));
  el.pushToPcBtn.addEventListener('click', pushClipboardToPc);
  el.pasteBtn.addEventListener('click', pasteFromPhone);

  el.clearBtn.addEventListener('click', () => {
    el.clipTextarea.value = '';
    el.clipImageCard.hidden = true;
    dirty = true; el.clipMeta.textContent = 'Cleared';
    autoResizeTextarea();
  });

  el.targetBadge.addEventListener('click', openDevicesSheet);
  el.closeDevicesBtn.addEventListener('click', closeDevicesSheet);
  el.devicesBackdrop.addEventListener('click', (e) => {
    if (e.target === el.devicesBackdrop) {
      closeDevicesSheet();
    }
  });

  el.historySearch.addEventListener('input', (e) => {
    state.searchQuery = e.target.value;
    renderHistory();
  });

  el.filterTabs.forEach((tab) => {
    tab.addEventListener('click', () => {
      state.filter = tab.dataset.filter || 'all';
      el.filterTabs.forEach((t) => {
        const active = t === tab;
        t.classList.toggle('is-active', active);
        t.setAttribute('aria-selected', active ? 'true' : 'false');
      });
      renderHistory();
    });
  });

  el.fileInput.addEventListener('change', (e) => {
    handleFiles(e.target.files);
    e.target.value = '';
  });

  ['dragenter', 'dragover'].forEach((evt) => {
    el.dropzone.addEventListener(evt, (e) => {
      e.preventDefault();
      e.stopPropagation();
      el.dropzone.classList.add('is-dragover');
    });
  });

  ['dragleave', 'drop'].forEach((evt) => {
    el.dropzone.addEventListener(evt, (e) => {
      e.preventDefault();
      e.stopPropagation();
      el.dropzone.classList.remove('is-dragover');
    });
  });

  el.dropzone.addEventListener('drop', (e) => {
    if (e.dataTransfer && e.dataTransfer.files) {
      handleFiles(e.dataTransfer.files);
    }
  });

  setInterval(() => {
    if (state.history.length > 0) {
      renderHistory();
    }
  }, 30000);

  // Boot
  autoResizeTextarea();
  updateQueueIndicators();
  if (offline) {
    setConnectionStatus('disconnected');
    document.getElementById('pairPrompt').hidden = false;
    el.fileInput.disabled = true;
    el.pushToPcBtn.disabled = true;
    renderHistory();
  } else {
    connectWebSocket();
  }
})();
