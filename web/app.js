const state = {
  jobId: null,
  job: null,
  root: null,
  current: null,
  parent: new Map(),
  poll: null,
  view: "map",
  ignores: ["/proc", "/sys", "/dev", "/run", "/mnt", "/media"],
  defaultIgnores: ["/proc", "/sys", "/dev", "/run", "/mnt", "/media"],
  ignoreDirty: false,
};

const $ = (selector) => document.querySelector(selector);
const refs = {
  path: $("#pathInput"), scan: $("#scanButton"), mode: $("#modeSelect"), workers: $("#workerSelect"),
  disks: $("#diskStrip"), progress: $("#progressCard"), progressPath: $("#progressPath"),
  workspace: $("#workspace"), welcome: $("#welcome"), treemap: $("#treemap"), treeRows: $("#treeRows"),
  mapView: $("#mapView"), treeView: $("#treeView"), empty: $("#emptyMap"), crumbs: $("#breadcrumbs"),
};

document.addEventListener("DOMContentLoaded", () => {
  loadStoredIgnores();
  loadDisks();
  renderIgnores();
  refs.scan.addEventListener("click", startScan);
  refs.path.addEventListener("keydown", (event) => event.key === "Enter" && startScan());
  $("#cancelButton").addEventListener("click", cancelScan);
  $("#themeButton").addEventListener("click", toggleTheme);
  $("#addIgnore").addEventListener("click", addIgnore);
  $("#ignoreInput").addEventListener("keydown", (event) => event.key === "Enter" && addIgnore());
  $("#resetIgnores").addEventListener("click", () => {
    state.ignores = [...state.defaultIgnores];
    state.ignoreDirty = true;
    storeIgnores();
    renderIgnores();
  });
  document.querySelectorAll(".view-switch button").forEach((button) => {
    button.addEventListener("click", () => setView(button.dataset.view));
  });
  if (localStorage.getItem("spaceboard-theme") === "dark") document.documentElement.classList.add("dark");
});

async function loadDisks() {
  try {
    const response = await fetch("/api/disks");
    const data = await response.json();
    if (Array.isArray(data.defaultIgnores)) {
      state.defaultIgnores = [...data.defaultIgnores];
      if (!state.ignoreDirty) state.ignores = [...data.defaultIgnores];
      renderIgnores();
    }
    refs.disks.innerHTML = "";
    data.disks.forEach((disk) => {
      const used = disk.total ? Math.round((disk.used / disk.total) * 100) : 0;
      const button = document.createElement("button");
      button.className = "disk-card";
      button.innerHTML = `
        <span class="disk-icon"><svg viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="16" rx="3"/><path d="M7 15h.01M11 15h6M6 9h12"/></svg></span>
        <span class="disk-copy"><strong>${escapeHTML(disk.name)}</strong><span>${formatBytes(disk.free)} free of ${formatBytes(disk.total)} · ${escapeHTML(disk.drive)}</span></span>
        <span class="disk-meter"><i style="width:${used}%"></i></span>`;
      button.addEventListener("click", () => {
        refs.path.value = disk.path;
        refs.path.focus();
      });
      refs.disks.appendChild(button);
    });
  } catch {
    refs.disks.innerHTML = "";
  }
}

async function startScan() {
  const path = refs.path.value.trim() || "/";
  clearInterval(state.poll);
  refs.scan.disabled = true;
  refs.scan.querySelector("span").textContent = "Starting…";
  try {
    const response = await fetch("/api/scans", {
      method: "POST",
      headers: {"Content-Type": "application/json"},
      body: JSON.stringify({path, workers: Number(refs.workers.value), mode: refs.mode.value, ignore: state.ignores}),
    });
    const data = await response.json();
    if (!response.ok) throw new Error(data.error || "Unable to start scan");
    state.jobId = data.id;
    state.job = data;
    refs.progress.classList.remove("hidden");
    refs.workspace.classList.add("hidden");
    refs.welcome.classList.add("hidden");
    refs.progressPath.textContent = path;
    $("#systemLabel").textContent = "Scan in progress";
    updateProgress(data);
    state.poll = setInterval(pollScan, 450);
    pollScan();
  } catch (error) {
    showToast(error.message);
    resetScanButton();
  }
}

async function pollScan() {
  if (!state.jobId) return;
  try {
    const response = await fetch(`/api/scans/${encodeURIComponent(state.jobId)}`);
    const data = await response.json();
    if (!response.ok) throw new Error(data.error || "Scan status unavailable");
    state.job = data;
    updateProgress(data);
    if (data.status !== "scanning") {
      clearInterval(state.poll);
      resetScanButton();
      if (data.status === "complete") showResult(data);
      else {
        refs.progress.classList.add("hidden");
        refs.welcome.classList.remove("hidden");
        $("#systemLabel").textContent = "Scanner ready";
        showToast(data.error || "Scan stopped");
      }
    }
  } catch (error) {
    clearInterval(state.poll);
    resetScanButton();
    showToast(error.message);
  }
}

function updateProgress(job) {
  const p = job.progress || {};
  $("#scanDirs").textContent = formatNumber(p.directories || 0);
  $("#scanFiles").textContent = formatNumber(p.files || 0);
  $("#scanBytes").textContent = formatBytes(p.bytes || 0);
  $("#scanWorkers").textContent = `${p.workers || "—"} / ${p.maxWorkers || "—"}`;
  const profile = p.drive === "hdd" ? "Mechanical-drive mode" : p.drive === "ssd" ? "Solid-state mode" : "Adaptive mode";
  $("#adaptiveNote").textContent = `${profile} · concurrency automatically adjusts to directory response time · ${formatNumber(p.queued || 0)} folders queued · ${formatNumber(p.skipped || 0)} paths skipped`;
  renderRecentFolders(job.recentFolders || []);
}

async function cancelScan() {
  if (!state.jobId) return;
  try {
    await fetch(`/api/scans/${encodeURIComponent(state.jobId)}`, {method: "DELETE"});
    $("#cancelButton").textContent = "Stopping…";
  } catch {
    showToast("Could not stop the scan");
  }
}

function showResult(job) {
  refs.progress.classList.add("hidden");
  refs.workspace.classList.remove("hidden");
  $("#systemLabel").textContent = "Scan complete";
  $("#cancelButton").textContent = "Stop scan";
  state.root = job.result;
  state.parent = new Map();
  indexTree(state.root, null);
  $("#scanDuration").textContent = formatDuration(job.durationMs);
  $("#totalDirs").textContent = formatNumber(job.progress.directories);
  $("#totalFiles").textContent = formatNumber(job.progress.files);
  $("#totalSkipped").textContent = formatNumber(job.progress.skipped);
  $("#totalErrors").textContent = formatNumber(job.progress.errors);
  $("#driveType").textContent = job.progress.drive || "unknown";
  $("#scanRoot").textContent = job.path;
  $("#scanRoot").title = job.path;
  renderCoverageIgnores(job.ignored || []);
  navigate(state.root);
}

function renderRecentFolders(paths) {
  const container = $("#recentFolders");
  container.innerHTML = "";
  if (!paths.length) {
    container.innerHTML = "<code>Waiting for the first folder…</code>";
    return;
  }
  [...paths].reverse().forEach((path) => {
    const item = document.createElement("code");
    item.textContent = path;
    item.title = path;
    container.appendChild(item);
  });
}

function renderCoverageIgnores(paths) {
  const container = $("#coverageIgnores");
  container.innerHTML = "";
  if (!paths.length) {
    container.innerHTML = "<code>None</code>";
    return;
  }
  paths.forEach((path) => {
    const item = document.createElement("code");
    item.textContent = path;
    item.title = path;
    container.appendChild(item);
  });
}

function addIgnore() {
  const input = $("#ignoreInput");
  const value = input.value.trim();
  if (!value) return;
  if (!state.ignores.includes(value)) state.ignores.push(value);
  state.ignoreDirty = true;
  storeIgnores();
  input.value = "";
  renderIgnores();
  input.focus();
}

function renderIgnores() {
  const list = $("#ignoreList");
  list.innerHTML = "";
  if (!state.ignores.length) {
    list.innerHTML = `<span class="tree-muted">Nothing is excluded.</span>`;
    return;
  }
  state.ignores.forEach((path, index) => {
    const chip = document.createElement("span");
    chip.className = "ignore-chip";
    const label = document.createElement("span");
    label.textContent = path;
    label.title = path;
    const remove = document.createElement("button");
    remove.type = "button";
    remove.textContent = "×";
    remove.setAttribute("aria-label", `Include ${path} in scans`);
    remove.addEventListener("click", () => {
      state.ignores.splice(index, 1);
      state.ignoreDirty = true;
      storeIgnores();
      renderIgnores();
    });
    chip.append(label, remove);
    list.appendChild(chip);
  });
}

function loadStoredIgnores() {
  try {
    const saved = JSON.parse(localStorage.getItem("spaceboard-ignores"));
    if (Array.isArray(saved) && saved.every((value) => typeof value === "string")) {
      state.ignores = [...saved];
      state.ignoreDirty = true;
    }
  } catch {
    localStorage.removeItem("spaceboard-ignores");
  }
}

function storeIgnores() {
  try {
    localStorage.setItem("spaceboard-ignores", JSON.stringify(state.ignores));
  } catch {
    // Scanning still works when browser storage is unavailable.
  }
}

function indexTree(node, parent) {
  if (parent) state.parent.set(node, parent);
  (node.children || []).forEach((child) => indexTree(child, node));
}

function navigate(node) {
  state.current = node;
  renderBreadcrumbs();
  renderSummary();
  renderTreemap();
  renderTree();
  renderLargest();
}

function renderBreadcrumbs() {
  const chain = [];
  let cursor = state.current;
  while (cursor) {
    chain.unshift(cursor);
    cursor = state.parent.get(cursor);
  }
  refs.crumbs.innerHTML = "";
  chain.forEach((item, index) => {
    if (index) refs.crumbs.insertAdjacentHTML("beforeend", "<i>›</i>");
    const button = document.createElement("button");
    button.textContent = item.name;
    button.title = item.path;
    button.addEventListener("click", () => navigate(item));
    refs.crumbs.appendChild(button);
  });
}

function renderSummary() {
  const node = state.current;
  $("#selectedSize").textContent = formatBytes(node.size);
  $("#selectedMeta").textContent = `${formatNumber(node.fileCount)} files · ${formatNumber(node.dirCount)} nested folders`;
}

function displayItems(node) {
  const items = [...(node.children || [])].map((child) => ({...child, ref: child, isFiles: false}));
  if (node.fileBytes > 0) {
    items.push({
      name: "Files in this folder", size: node.fileBytes, fileCount: Math.max(0, node.fileCount - sum(items, "fileCount")),
      dirCount: 0, isFiles: true,
    });
  }
  return items.filter((item) => item.size > 0).sort((a, b) => b.size - a.size);
}

function renderTreemap() {
  const items = displayItems(state.current);
  refs.treemap.innerHTML = "";
  refs.empty.classList.toggle("hidden", items.length > 0);
  if (!items.length) return;
  const bounds = {x: 0, y: 0, w: refs.treemap.clientWidth, h: refs.treemap.clientHeight};
  const rects = binaryTreemap(items, bounds);
  rects.forEach(({item, x, y, w, h}, index) => {
    if (w < 2 || h < 2) return;
    const tile = document.createElement("button");
    const level = Math.min(4, Math.floor(index / Math.max(1, items.length / 5)));
    tile.className = `tile level-${level}${item.isFiles ? " file-tile" : ""}`;
    tile.style.cssText = `left:${x}px;top:${y}px;width:${w}px;height:${h}px`;
    tile.setAttribute("role", "listitem");
    tile.title = `${item.name} · ${formatBytes(item.size)} · ${percent(item.size, state.current.size)}`;
    tile.innerHTML = `<strong>${escapeHTML(item.name)}</strong><span>${formatBytes(item.size)} · ${percent(item.size, state.current.size)}</span>`;
    if (!item.isFiles) {
      tile.addEventListener("click", () => navigate(item.ref));
      tile.addEventListener("dblclick", () => navigate(item.ref));
    } else {
      tile.disabled = true;
    }
    refs.treemap.appendChild(tile);
  });
}

function binaryTreemap(items, bounds) {
  const result = [];
  function split(group, rect) {
    if (!group.length) return;
    if (group.length === 1) {
      result.push({item: group[0], ...rect});
      return;
    }
    const total = group.reduce((n, item) => n + item.size, 0);
    let running = 0, splitAt = 1;
    for (let i = 0; i < group.length - 1; i++) {
      running += group[i].size;
      splitAt = i + 1;
      if (running >= total / 2) break;
    }
    const ratio = Math.max(.04, Math.min(.96, running / total));
    if (rect.w >= rect.h) {
      const firstWidth = Math.round(rect.w * ratio);
      split(group.slice(0, splitAt), {x: rect.x, y: rect.y, w: firstWidth, h: rect.h});
      split(group.slice(splitAt), {x: rect.x + firstWidth, y: rect.y, w: rect.w - firstWidth, h: rect.h});
    } else {
      const firstHeight = Math.round(rect.h * ratio);
      split(group.slice(0, splitAt), {x: rect.x, y: rect.y, w: rect.w, h: firstHeight});
      split(group.slice(splitAt), {x: rect.x, y: rect.y + firstHeight, w: rect.w, h: rect.h - firstHeight});
    }
  }
  split(items, bounds);
  return result;
}

function renderTree() {
  const items = displayItems(state.current);
  refs.treeRows.innerHTML = "";
  items.forEach((item) => {
    const row = document.createElement(item.isFiles ? "div" : "button");
    row.className = `tree-row${item.isFiles ? " static" : ""}`;
    if (!item.isFiles) row.type = "button";
    row.innerHTML = `
      <div class="tree-name"><i class="folder-dot"></i><span>${escapeHTML(item.name)}</span></div>
      <strong>${formatBytes(item.size)}</strong>
      <span class="share-bar" title="${percent(item.size, state.current.size)}"><i style="width:${Math.max(1, item.size / state.current.size * 100)}%"></i></span>
      <span class="tree-muted">${formatNumber((item.fileCount || 0) + (item.dirCount || 0))}</span>`;
    if (!item.isFiles) row.addEventListener("click", () => navigate(item.ref));
    refs.treeRows.appendChild(row);
  });
}

function renderLargest() {
  const children = (state.current.children || []).slice(0, 5);
  $("#largestList").innerHTML = children.length ? "" : `<span class="tree-muted">No subfolders in this location.</span>`;
  children.forEach((child, index) => {
    const row = document.createElement("button");
    row.type = "button";
    row.className = "rank-item";
    row.innerHTML = `<b>0${index + 1}</b><span>${escapeHTML(child.name)}</span><i class="rank-track"><i style="width:${Math.max(1, child.size / state.current.size * 100)}%"></i></i><em>${formatBytes(child.size)}</em>`;
    row.addEventListener("click", () => navigate(child));
    $("#largestList").appendChild(row);
  });
}

function setView(view) {
  state.view = view;
  document.querySelectorAll(".view-switch button").forEach((button) => button.classList.toggle("active", button.dataset.view === view));
  refs.mapView.classList.toggle("hidden", view !== "map");
  refs.treeView.classList.toggle("hidden", view !== "tree");
  if (view === "map") requestAnimationFrame(renderTreemap);
}

function resetScanButton() {
  refs.scan.disabled = false;
  refs.scan.querySelector("span").textContent = "Scan now";
}

function toggleTheme() {
  document.documentElement.classList.toggle("dark");
  localStorage.setItem("spaceboard-theme", document.documentElement.classList.contains("dark") ? "dark" : "light");
}

function showToast(message) {
  const toast = $("#toast");
  toast.textContent = message;
  toast.classList.remove("hidden");
  clearTimeout(showToast.timer);
  showToast.timer = setTimeout(() => toast.classList.add("hidden"), 3500);
}

function formatBytes(bytes) {
  if (!Number.isFinite(Number(bytes)) || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const index = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const value = bytes / 1024 ** index;
  return `${value >= 100 || index === 0 ? value.toFixed(0) : value >= 10 ? value.toFixed(1) : value.toFixed(2)} ${units[index]}`;
}
function formatNumber(value) { return new Intl.NumberFormat().format(value || 0); }
function formatDuration(ms) { return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(ms < 10000 ? 1 : 0)} sec`; }
function percent(value, total) { return total ? `${(value / total * 100).toFixed(value / total < .01 ? 1 : 0)}%` : "0%"; }
function sum(items, key) { return items.reduce((total, item) => total + (item[key] || 0), 0); }
function escapeHTML(value) {
  return String(value).replace(/[&<>"']/g, (char) => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#039;"}[char]));
}

let resizeFrame;
window.addEventListener("resize", () => {
  cancelAnimationFrame(resizeFrame);
  resizeFrame = requestAnimationFrame(() => state.current && state.view === "map" && renderTreemap());
});
