(() => {
  const ACTIONS = {
    MUTE: "com.kowalsky.opendeck-audio.app-mute",
    VOL_UP: "com.kowalsky.opendeck-audio.app-vol-up",
    VOL_DOWN: "com.kowalsky.opendeck-audio.app-vol-down",
    PAGE_PREV: "com.kowalsky.opendeck-audio.page-prev",
    PAGE_NEXT: "com.kowalsky.opendeck-audio.page-next",
    MASTER: "com.kowalsky.opendeck-audio.master",
  };

  let ws = null;
  let piUUID = "";
  let actionUUID = "";
  let actionContext = "";
  let actionSettings = {};
  let globalSettings = {
    hideCorked: true,
    disappearDelaySec: 3,
    groupByApp: true,
    sortMode: "appearance",
    maxVolume: 150,
    volumeStep: 5,
    emptyStyle: "blank",
    ignoredApps: [
      "speech-dispatcher",
      "speech-dispatcher-dummy",
      "canberra-gtk-play",
      "libcanberra",
      "gsd-media-keys",
      "org.kde.plasma.notifications",
      "knotify",
      "dunst",
      "mako",
    ],
  };

  const $ = (id) => document.getElementById(id);

  // Populate slot selector 1..32 (Stream Deck XL has 32 keys).
  const slotSelect = $("slot");
  for (let i = 1; i <= 32; i++) {
    const opt = document.createElement("option");
    opt.value = String(i);
    opt.textContent = `Slot ${i}`;
    slotSelect.appendChild(opt);
  }

  function send(msg) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(msg));
    }
  }

  function sendToPlugin(payload) {
    send({
      event: "sendToPlugin",
      action: actionUUID,
      context: piUUID,
      payload,
    });
  }

  function saveActionSettings() {
    send({
      event: "setSettings",
      context: piUUID,
      payload: actionSettings,
    });
  }

  function saveGlobalSettings() {
    send({
      event: "setGlobalSettings",
      context: piUUID,
      payload: globalSettings,
    });
  }

  function updateSectionVisibility() {
    const isDynamic =
      actionUUID === ACTIONS.MUTE ||
      actionUUID === ACTIONS.VOL_UP ||
      actionUUID === ACTIONS.VOL_DOWN;
    const isVol =
      actionUUID === ACTIONS.VOL_UP || actionUUID === ACTIONS.VOL_DOWN;
    const isMute = actionUUID === ACTIONS.MUTE;
    const isPage =
      actionUUID === ACTIONS.PAGE_PREV || actionUUID === ACTIONS.PAGE_NEXT;
    const isMaster = actionUUID === ACTIONS.MASTER;

    $("sec-app-slot").hidden = !isDynamic;
    $("row-step").hidden = !isVol;
    $("row-show-info").hidden = !isVol;
    $("row-long-press").hidden = !isMute;
    $("sec-page").hidden = !isPage;
    $("sec-master").hidden = !isMaster;

    if (isMaster) {
      const mode = actionSettings.mode || "mute";
      $("row-master-step").hidden = mode === "mute";
      $("row-master-long").hidden = mode !== "mute";
    }
  }

  function hydrateActionForm() {
    $("slot").value = String(actionSettings.slot || 0);
    $("step").value = String(actionSettings.step || 0);
    $("showAppInfo").checked = actionSettings.showAppInfo !== false;
    $("longPressAction").value = actionSettings.longPressAction || "reset100";

    $("masterTarget").value = actionSettings.target || "sink";
    $("masterMode").value = actionSettings.mode || "mute";
    $("masterStep").value = String(actionSettings.step || 0);
    $("masterLongPress").value = actionSettings.longPressAction || "reset100";

    $("pageSizeOverride").value = String(actionSettings.pageSizeOverride || 0);

    updateSectionVisibility();
  }

  function hydrateGlobalForm() {
    $("g-hideCorked").checked = globalSettings.hideCorked !== false;
    $("g-disappearDelaySec").value = String(
      globalSettings.disappearDelaySec ?? 3
    );
    $("g-groupByApp").checked = globalSettings.groupByApp !== false;
    $("g-sortMode").value = globalSettings.sortMode || "appearance";
    $("g-emptyStyle").value = globalSettings.emptyStyle || "blank";
    $("g-volumeStep").value = String(globalSettings.volumeStep || 5);
    $("g-maxVolume").value = String(globalSettings.maxVolume || 150);
    const ignored = Array.isArray(globalSettings.ignoredApps)
      ? globalSettings.ignoredApps
      : [];
    $("g-ignoredApps").value = ignored.join(", ");
  }

  function renderStatus(payload) {
    if (payload.resolvedSlot > 0) {
      const modeLabel =
        Number(actionSettings.slot || 0) === 0
          ? `Auto → Slot ${payload.resolvedSlot}`
          : `Pinned Slot ${payload.resolvedSlot}`;
      $("resolved-slot-badge").textContent = modeLabel;
    }

    const listEl = $("active-apps-list");
    listEl.innerHTML = "";
    const apps = Array.isArray(payload.apps) ? payload.apps : [];
    if (apps.length === 0) {
      const empty = document.createElement("div");
      empty.className = "empty-msg";
      empty.textContent = "No active audio streams detected.";
      listEl.appendChild(empty);
      return;
    }

    for (const app of apps) {
      const item = document.createElement("div");
      item.className = "app-item";

      const slotSpan = document.createElement("span");
      slotSpan.className = "app-slot";
      slotSpan.textContent = `#${app.slot}`;

      const nameSpan = document.createElement("span");
      nameSpan.className = "app-name";
      nameSpan.textContent =
        app.displayName + (app.inGrace ? " (fading…)" : "");

      const volSpan = document.createElement("span");
      volSpan.className = "app-vol" + (app.muted ? " muted" : "");
      volSpan.textContent = app.muted ? "MUTED" : `${app.volume}%`;

      item.append(slotSpan, nameSpan, volSpan);
      listEl.appendChild(item);
    }
  }

  // Bind Action form listeners.
  $("slot").addEventListener("change", () => {
    actionSettings.slot = Number($("slot").value) || 0;
    saveActionSettings();
  });
  $("step").addEventListener("change", () => {
    actionSettings.step = Math.max(0, Math.min(50, Number($("step").value) || 0));
    saveActionSettings();
  });
  $("showAppInfo").addEventListener("change", () => {
    actionSettings.showAppInfo = $("showAppInfo").checked;
    saveActionSettings();
  });
  $("longPressAction").addEventListener("change", () => {
    actionSettings.longPressAction = $("longPressAction").value;
    saveActionSettings();
  });

  $("masterTarget").addEventListener("change", () => {
    actionSettings.target = $("masterTarget").value;
    saveActionSettings();
  });
  $("masterMode").addEventListener("change", () => {
    actionSettings.mode = $("masterMode").value;
    updateSectionVisibility();
    saveActionSettings();
  });
  $("masterStep").addEventListener("change", () => {
    actionSettings.step = Math.max(0, Math.min(50, Number($("masterStep").value) || 0));
    saveActionSettings();
  });
  $("masterLongPress").addEventListener("change", () => {
    actionSettings.longPressAction = $("masterLongPress").value;
    saveActionSettings();
  });
  $("pageSizeOverride").addEventListener("change", () => {
    actionSettings.pageSizeOverride = Math.max(
      0,
      Math.min(32, Number($("pageSizeOverride").value) || 0)
    );
    saveActionSettings();
  });

  // Bind Global Settings form listeners.
  $("g-hideCorked").addEventListener("change", () => {
    globalSettings.hideCorked = $("g-hideCorked").checked;
    saveGlobalSettings();
  });
  $("g-disappearDelaySec").addEventListener("change", () => {
    const val = parseFloat($("g-disappearDelaySec").value);
    globalSettings.disappearDelaySec = Number.isFinite(val)
      ? Math.max(0, Math.min(300, val))
      : 3;
    saveGlobalSettings();
  });
  $("g-groupByApp").addEventListener("change", () => {
    globalSettings.groupByApp = $("g-groupByApp").checked;
    saveGlobalSettings();
  });
  $("g-sortMode").addEventListener("change", () => {
    globalSettings.sortMode = $("g-sortMode").value;
    saveGlobalSettings();
  });
  $("g-emptyStyle").addEventListener("change", () => {
    globalSettings.emptyStyle = $("g-emptyStyle").value;
    saveGlobalSettings();
  });
  $("g-volumeStep").addEventListener("change", () => {
    globalSettings.volumeStep = Math.max(
      1,
      Math.min(50, Number($("g-volumeStep").value) || 5)
    );
    saveGlobalSettings();
  });
  $("g-maxVolume").addEventListener("change", () => {
    globalSettings.maxVolume = Number($("g-maxVolume").value) || 150;
    saveGlobalSettings();
  });
  $("g-ignoredApps").addEventListener("change", () => {
    globalSettings.ignoredApps = $("g-ignoredApps")
      .value.split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    saveGlobalSettings();
  });

  $("btn-refresh").addEventListener("click", () => {
    sendToPlugin({ type: "refresh" });
  });

  function connectOpenActionSocket(
    port,
    propertyInspectorUUID,
    registerEvent,
    _info,
    actionInfoRaw
  ) {
    piUUID = propertyInspectorUUID;

    try {
      const actionInfo =
        typeof actionInfoRaw === "string"
          ? JSON.parse(actionInfoRaw)
          : actionInfoRaw || {};
      actionUUID = actionInfo.action || "";
      actionContext = actionInfo.context || propertyInspectorUUID;
      if (actionInfo.payload && actionInfo.payload.settings) {
        actionSettings = { ...actionInfo.payload.settings };
      }
    } catch (_) {
      actionContext = propertyInspectorUUID;
    }

    hydrateActionForm();
    hydrateGlobalForm();

    ws = new WebSocket(`ws://127.0.0.1:${port}`);
    ws.onopen = () => {
      send({ event: registerEvent, uuid: piUUID });
      send({ event: "getSettings", context: piUUID });
      send({ event: "getGlobalSettings", context: piUUID });
      sendToPlugin({ type: "getStatus" });
    };

    ws.onmessage = (evt) => {
      let msg;
      try {
        msg = JSON.parse(evt.data);
      } catch (_) {
        return;
      }

      if (msg.event === "didReceiveSettings") {
        actionSettings = (msg.payload && msg.payload.settings) || {};
        hydrateActionForm();
      } else if (msg.event === "didReceiveGlobalSettings") {
        const incoming = msg.payload && msg.payload.settings;
        if (incoming && Object.keys(incoming).length > 0) {
          globalSettings = { ...globalSettings, ...incoming };
          hydrateGlobalForm();
        }
      } else if (msg.event === "sendToPropertyInspector") {
        if (msg.payload && msg.payload.type === "status") {
          if (msg.payload.globalConfig) {
            globalSettings = { ...globalSettings, ...msg.payload.globalConfig };
            hydrateGlobalForm();
          }
          renderStatus(msg.payload);
        }
      }
    };
  }

  window.connectOpenActionSocket = connectOpenActionSocket;
  window.connectElgatoStreamDeckSocket = connectOpenActionSocket;
})();
