const $ = (id) => document.getElementById(id);
const call = (method, ...args) => window.mygo.call(`Remote.${method}`, ...args);
const actions = {
  swipe_right: { label: "上一页", hint: "手指右滑", angle: 0 },
  swipe_left: { label: "下一页", hint: "手指左滑", angle: 180 },
  swipe_up: { label: "手指上滑", angle: -90 },
  swipe_down: { label: "手指下滑", angle: 90 },
  scroll_up: { label: "向上慢滚", hint: "手指缓慢下滑", angle: 90 },
  scroll_down: { label: "向下慢滚", hint: "手指缓慢上滑", angle: -90 },
  back: { label: "返回上一级", hint: "Android 系统返回", angle: 180 },
  home: { label: "回到主屏", hint: "Android 主屏幕", icon: "home" },
  volume_down: { label: "降低音量", hint: "媒体音量", icon: "audio", glyph: "−" },
  volume_up: { label: "提高音量", hint: "媒体音量", icon: "audio", glyph: "+" },
  media_toggle: { label: "播放 / 暂停", hint: "媒体播放", icon: "audio", glyph: "⏯︎" },
};
const pageLabels = ["上一页", "下一页"];
const swipePresets = new Set(["reading", "reading-rtl", "video", "video-reversed"]);
const signalLabels = { good: "良", fair: "中", weak: "弱" };

function signalText(signal) {
  return signal ? `${signal.dbm} dBm · ${signalLabels[signal.quality]}` : "--";
}

const phases = {
  scanning: "\u626b\u63cf\u4e2d", connecting: "\u8fde\u63a5\u4e2d", disconnecting: "\u6b63\u5728\u65ad\u5f00",
  pairing: "\u914d\u5bf9\u4e2d", reconnecting: "\u81ea\u52a8\u91cd\u8fde\u4e2d",
};
let state;
let capture = null;
let editing = false;
let renderVersion = 0;
let phoneList = "";
let pulseTimer;
let logVersion = 0;
let logText = "";

// Keycap labels used to switch size on a character-count cutoff, so "PageUp" and
// "PageDown" landed on unrelated sizes. Both keycaps now share ONE size: the
// largest that still fits the longer of the two labels.
const keyCanvas = document.createElement("canvas");
const keyContext = keyCanvas.getContext("2d");
const rootStyle = getComputedStyle(document.documentElement);
const keySizes = rootStyle.getPropertyValue("--key-fit-sizes").trim().split(/\s+/).map(parseFloat);
const keyFont = (size) => `800 ${size}px ${rootStyle.getPropertyValue("--font")}`;

// Horizontal room a label has inside one key, in CSS pixels. The arrow sits
// above the label, so only a row layout has to give up width for it.
function keyRoom(card) {
  if (!card || !card.clientWidth) return 0;
  const style = getComputedStyle(card);
  const padding = (parseFloat(style.paddingLeft) || 0) + (parseFloat(style.paddingRight) || 0);
  let beside = 0;
  if (!style.flexDirection.startsWith("column")) {
    const arrow = card.querySelector(".direction");
    beside = (parseFloat(style.columnGap) || 0) + (arrow ? arrow.getBoundingClientRect().width : 0);
  }
  return card.clientWidth - padding - beside;
}

// Largest size from the scale whose rendered width fits `room`.
function sizeThatFits(text, room, sizes) {
  if (!keyContext || room <= 0) return sizes.at(-1);
  for (const size of sizes) {
    keyContext.font = keyFont(size);
    if (keyContext.measureText(text).width <= room) return size;
  }
  return sizes.at(-1);
}

// One size for both cards, so the two labels never look unrelated.
function sharedKeycapSize(labels) {
  const room = Math.min(keyRoom($("prev-send")), keyRoom($("next-send")));
  const rem = parseFloat(rootStyle.fontSize);
  const sizes = keySizes.map((size) => size * rem);
  if (room <= 0) return sizes[0];
  let size = sizes[0];
  for (const label of labels) size = Math.min(size, sizeThatFits(label, room, sizes));
  return size;
}

function render(next) {
  const prev = state;
  state = next;
  const busy = Boolean(state.phase);
  const connected = Boolean(state.device);
  const reconnecting = state.phase === "reconnecting";
  const waiting = state.phones.length > 0 && !connected && !reconnecting && state.phase !== "scanning";
  $("connection").dataset.connected = connected;
  $("connection").dataset.busy = busy;
  $("connection").dataset.phase = state.phase || "";
  document.body.dataset.busy = busy;
  // The section dots: a filled dot means that part is live right now.
  document.querySelector(".connection-section").dataset.ready = String(connected);
  document.querySelector(".gesture-section").dataset.ready = String(connected);
  $("connection").textContent = phases[state.phase] || (connected ? "\u5df2\u8fde\u63a5" : "\u672a\u8fde\u63a5");
  $("scan").disabled = (busy && !reconnecting) || connected;
  $("scan").textContent = state.phase === "scanning" ? "\u626b\u63cf\u4e2d\u2026" : (state.phones.length ? "\u91cd\u65b0\u626b\u63cf" : "\u626b\u63cf\u624b\u673a");
  $("initial").hidden = Boolean(state.message || connected || waiting);
  $("pair").hidden = !waiting;
  $("connect").disabled = !waiting || busy;
  $("phones").disabled = busy;
  $("code").disabled = busy;
  if (connected && !prev?.device) $("code").value = "";
  $("connected").hidden = !connected && !reconnecting;
  $("connected").dataset.online = connected;
  $("device-caption").textContent = reconnecting ? "\u4e0a\u6b21\u8fde\u63a5" : "\u5f53\u524d\u624b\u673a";
  $("device").textContent = state.device || state.reconnectingTo || "";
  $("telemetry").hidden = !connected;
  const battery = state.battery;
  const batteryPercent = battery?.percent <= 100 ? `${battery.percent}%` : "--";
  $("battery").textContent = `电量 ${batteryPercent}${battery?.charging ? " · 充电中" : ""}`;
  $("signal").textContent = `信号 ${signalText(state.signal)}`;
  $("disconnect").disabled = busy && !reconnecting;
  $("disconnect").textContent = reconnecting ? "\u53d6\u6d88\u91cd\u8fde" : "\u65ad\u5f00";
  $("message").hidden = !state.message;
  if ($("message").textContent !== state.message) $("message").textContent = state.message;
  $("message").dataset.error = state.problem;
  $("auto-reconnect").disabled = false;
  $("auto-reconnect").checked = state.settings.autoReconnect;
  $("minimize-to-tray").disabled = false;
  $("minimize-to-tray").checked = state.settings.minimizeToTray;
  const notice = state.trayNotice || "";
  $("tray-notice").hidden = !notice;
  if ($("tray-notice").textContent !== notice) $("tray-notice").textContent = notice;
  // A remembered key means the code field may stay empty on the next connection.
  $("code").placeholder = state.remembered ? "已记住，可留空" : "32 位连接码";
  $("pair-extra").hidden = !(waiting || connected);
  $("remembered-hint").hidden = !state.remembered;
  $("forget").hidden = !state.remembered;
  $("pair-device").hidden = connected || busy;
  $("pairing").hidden = !state.pairing;
  if (state.pairing) $("pair-code").textContent = state.pairCode || "";
  const list = JSON.stringify(state.phones);
  if (list !== phoneList) {
    phoneList = list;
    const selected = $("phones").value;
    $("phones").replaceChildren(...state.phones.map((phone) =>
      new Option(`${phone.name} · ${signalText(phone.signal)} · ${phone.id.slice(6, 12)}`, phone.id)));
    if (state.phones.some((phone) => phone.id === selected)) $("phones").value = selected;
  }

  $("mode").disabled = Boolean(capture || editing);
  $("mode").value = state.settings.mode;
  const custom = state.settings.mode === "custom";
  const showAction = custom || state.settings.mode === "media";
  $("custom-mapping").hidden = !custom;
  $("prev-action").value = state.settings.actionA;
  $("next-action").value = state.settings.actionB;
  $("prev-action").disabled = $("next-action").disabled = Boolean(capture || editing);
  const labels = ["prev", "next"].map((action) => (state.settings[action] || "").replace("Super", "Win"));
  const keycap = sharedKeycapSize(labels);
  ["prev", "next"].forEach((action, i) => {
    const text = labels[i];
    const send = $(`${action}-send`);
    const kbd = $(`${action}-key`);
    kbd.textContent = text;
    kbd.classList.toggle("combo", text.includes("+"));
    kbd.style.setProperty("--kbd-size", `${keycap}px`);
    const { angle = 0, hint, label: mappedLabel, icon = "arrow", glyph = "" } = actions[state.actions[i]];
    const paging = swipePresets.has(state.settings.mode);
    const label = paging ? pageLabels[i] : mappedLabel;
    send.style.setProperty("--angle", `${angle}deg`);
    const direction = send.querySelector(".direction");
    direction.dataset.icon = icon;
    direction.textContent = glyph;
    const keyAction = $(`${action}-key-action`);
    keyAction.textContent = label;
    keyAction.hidden = !showAction;
    const footerLabel = $(`${action}-label`);
    footerLabel.textContent = label;
    footerLabel.hidden = showAction;
    const footerHint = $(`${action}-direction`);
    footerHint.textContent = hint || (paging ? mappedLabel : "");
    footerHint.hidden = !footerHint.textContent;
    send.setAttribute("aria-label", `试发${label}（${text}）`);
    send.disabled = !connected || busy || Boolean(capture || editing);
    const edit = $(`${action}-edit`);
    edit.setAttribute("aria-label", `\u4fee\u6539${label}\u5feb\u6377\u952e`);
    edit.disabled = Boolean(capture || editing);
  });
  if (prev && state.sent !== prev.sent) {
    clearTimeout(pulseTimer);
    document.querySelectorAll(".pulse").forEach((elem) => elem.classList.remove("pulse"));
    const sent = $(`${state.last}-send`);
    sent.classList.remove("pulse");
    void sent.offsetWidth;
    sent.classList.add("pulse");
    pulseTimer = setTimeout(() => sent.classList.remove("pulse"), 460);
  }
  $("global").disabled = (!connected && !state.global) || Boolean(capture || editing);
  $("global").setAttribute("aria-pressed", String(state.global));
  $("global").textContent = state.global ? "\u6682\u505c" : "\u542f\u7528";
}

async function refresh() {
  const version = ++renderVersion;
  const next = await call("State");
  if (version !== renderVersion) return;
  render(next);
  if ($("diagnostics").open) await refreshDiagnostics();
}

const diagnosticLabels = {
  info: "信息", warn: "警告", error: "错误",
  scan: "扫描", connect: "连接", pair: "配对", reconnect: "重连",
  command: "指令", telemetry: "遥测", settings: "设置",
};

async function refreshDiagnostics() {
  const version = ++logVersion;
  const entries = await call("Diagnostics");
  if (version !== logVersion || !$("diagnostics").open) return;
  const text = entries.map(({ timestamp, level, category, message, latencyMs }) => {
    const time = new Date(timestamp).toLocaleTimeString("zh-CN", { hour12: false });
    const latency = latencyMs == null ? "" : ` · ${latencyMs} ms`;
    return `${time}  [${diagnosticLabels[level]}] [${diagnosticLabels[category]}] ${message}${latency}`;
  }).join("\n");
  const log = $("log");
  if (text !== logText) {
    const atBottom = Math.ceil(log.scrollTop + log.clientHeight) >= log.scrollHeight;
    log.textContent = logText = text;
    log.hidden = !entries.length;
    if (atBottom) log.scrollTop = log.scrollHeight;
  }
  $("log-empty").hidden = Boolean(entries.length);
  $("copy-log").disabled = $("clear-log").disabled = !entries.length;
}

async function changeLog(method, message) {
  try {
    await call(method);
    await refreshDiagnostics();
    $("log-notice").textContent = message;
  } catch (error) {
    showError(error);
  }
}

function showError(error) {
  $("alert").textContent = error?.message || String(error);
  $("alert").hidden = false;
}

async function change(method, ...args) {
  $("alert").hidden = true;
  try {
    await call(method, ...args);
  } catch (error) {
    showError(error);
  }
  await refresh().catch(showError);
}

const namedKeys = {
  ArrowUp: "Up", ArrowDown: "Down", ArrowLeft: "Left", ArrowRight: "Right",
  PageUp: "PageUp", PageDown: "PageDown", Home: "Home", End: "End", Space: "Space",
  Enter: "Enter", Tab: "Tab", Backspace: "Backspace", Delete: "Delete", Insert: "Insert",
  Escape: "Escape",
};

function readKey(event) {
  const code = event.code;
  const key = namedKeys[code] || (/^Key[A-Z]$|^Digit[0-9]$/.test(code) ? code.slice(-1) : /^F\d+$/.test(code) ? code : "");
  if (!key) return "";
  return [event.ctrlKey && "Ctrl", event.altKey && "Alt", event.shiftKey && "Shift", event.metaKey && "Super", key].filter(Boolean).join("+");
}

async function startCapture(action) {
  editing = true;
  render(state);
  const restoreGlobal = state.global;
  try {
    if (restoreGlobal) await call("SetGlobal", false);
      capture = { action, restoreGlobal, previous: state.settings[action] };
    $("capture").hidden = false;
    $("capture").textContent = "\u6309\u4e0b\u65b0\u5feb\u6377\u952e\uff0cEsc \u53d6\u6d88\u3002";
    $("capture").focus();
  } catch (error) {
    showError(error);
  } finally {
    editing = false;
    await refresh().catch(showError);
  }
}

async function finishCapture(key) {
  if (!capture) return;
  const { action, restoreGlobal, previous } = capture;
  capture = null;
  editing = true;
  $("capture").hidden = true;
  let changed = false;
  try {
    if (key && key !== previous) {
      await call("SetKey", action, key);
      changed = true;
    }
  } catch (error) {
    showError(error);
  }
  if (restoreGlobal) {
    try {
      await call("SetGlobal", true);
    } catch (error) {
      showError(error);
      if (changed) {
        try {
          await call("SetKey", action, previous);
          await call("SetGlobal", true);
        } catch (restoreError) {
          showError(restoreError);
        }
      }
    }
  }
  editing = false;
  await refresh().catch(showError);
  $(`${action}-edit`).focus();
}

document.addEventListener("keydown", (event) => {
  if (editing) return;
  const key = readKey(event);
  if (capture) {
    event.preventDefault();
    event.stopPropagation();
    if (key && !event.repeat && !event.isComposing) void finishCapture(key === "Escape" ? "" : key);
    return;
  }
  if (!state?.device || state.global || event.target.closest("input,select,pre,summary") || event.isComposing) return;
  const action = key === state.settings.prev ? "prev" : key === state.settings.next ? "next" : "";
  if (!action) return;
  event.preventDefault();
  if (!event.repeat && !state.phase) void change("Send", action);
}, true);
window.addEventListener("blur", () => { if (capture) void finishCapture(""); });
$("scan").onclick = () => change("Scan");
$("auto-reconnect").onchange = (event) => change("SetAutoReconnect", event.target.checked);
$("minimize-to-tray").onchange = (event) => change("SetMinimizeToTray", event.target.checked);
$("pair").onsubmit = (event) => {
  event.preventDefault();
  void change("Connect", $("phones").value, $("code").value);
};
$("disconnect").onclick = () => change("Disconnect");
$("forget").onclick = () => change("ForgetSecret");
$("pair-device").onclick = () => change("Pair", $("phones").value);
$("mode").onchange = () => change("SetMode", $("mode").value);
$("global").onclick = () => change("SetGlobal", !state.global);
$("diagnostics").ontoggle = () => {
  $("log-notice").textContent = "";
  if ($("diagnostics").open) void refreshDiagnostics().catch(showError);
};
$("copy-log").onclick = () => changeLog("CopyDiagnostics", "已复制。");
$("clear-log").onclick = () => changeLog("ClearDiagnostics", "已清空。");
for (const action of ["prev", "next"]) {
  const select = $(`${action}-action`);
  select.replaceChildren(...Object.entries(actions).map(([id, { label, hint }]) =>
    new Option(id.startsWith("swipe_") && hint ? `${label} · ${hint}` : label, id)));
  select.onchange = () => change("SetAction", action, select.value);
  $(`${action}-send`).onclick = () => change("Send", action);
  $(`${action}-edit`).onclick = () => { $("alert").hidden = true; void startCapture(action); };
}
refresh().then(() => setInterval(() => refresh().catch(showError), 400)).catch(showError);
