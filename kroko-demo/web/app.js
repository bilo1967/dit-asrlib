"use strict";

const ui = Object.fromEntries([...document.querySelectorAll("[id]")].map((element) => [element.id, element]));
const audioRate = 16000;
const prefsFile = "preferences.json";
const durationFormat = new Intl.NumberFormat("it-IT", { maximumFractionDigits: 2 });
const microphoneFallback = "Microfono di sistema";
let preferences;
let prefsWrite = Promise.resolve();
let active;
let loadedFile;
let originalJSON = "";
let editorRequest = 0;

function showStatus(text, error = false) {
  ui.status.textContent = text;
  ui.status.title = text;
  ui.status.classList.toggle("error", error);
}

function showConfigStatus(text, error = false) {
  ui["config-status"].textContent = text;
  ui["config-status"].classList.toggle("error", error);
}

async function request(path, options) {
  const response = await fetch(path, options);
  if (!response.ok) throw new Error((await response.text()).trim() || response.statusText);
  return response;
}

async function readFile(name) {
  return (await request(`/api/config/${name}`)).text();
}

async function writeFile(name, text) {
  const response = await request(`/api/config/${name}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: text,
  });
  return response.text();
}

function selectedModel(model) {
  const aliases = {
    "64": "Kroko-IT-Community-64-L-Streaming-001.data",
    "128": "Kroko-IT-Community-128-L-Streaming-001.data",
    pro32: "Kroko-IT-Pro-32-L-Streaming-001.data",
  };
  return aliases[model] || model;
}

async function listMicrophones() {
  const devices = await navigator.mediaDevices.enumerateDevices();
  const options = [new Option(microphoneFallback, "")];
  for (const device of devices) {
    if (device.kind !== "audioinput" || !device.deviceId || device.deviceId === "default") continue;
    options.push(new Option(device.label || `Microfono ${options.length}`, device.deviceId));
  }
  const saved = preferences?.microphone || "";
  if (saved && !options.some((option) => option.value === saved)) {
    options.push(new Option("Microfono salvato (non rilevato)", saved));
  }
  ui.microphone.replaceChildren(...options);
  ui.microphone.value = saved;
}

function persistSelection() {
  const next = { microphone: ui.microphone.value, model: ui.model.value };
  preferences = next;
  prefsWrite = prefsWrite.catch(() => {}).then(() => writeFile(prefsFile, JSON.stringify(next)));
  return prefsWrite;
}

async function initialize() {
  try {
    const response = await request("/api/models");
    for (const model of await response.json()) {
      ui.model.add(new Option(`${model.language} · ${model.label}`, model.id));
    }
    await refreshPreferences();
    if (navigator.mediaDevices) showStatus("Pronto");
    else showStatus("Il browser non può accedere ai microfoni.", true);
  } catch (error) {
    showStatus(error.message, true);
  }
}

async function refreshPreferences() {
  preferences = JSON.parse(await readFile(prefsFile));
  ui.model.value = selectedModel(preferences.model);
  if (navigator.mediaDevices) await listMicrophones();
  ui.toggle.disabled = !ui.model.value || !navigator.mediaDevices;
}

function setSessionControls(session) {
  ui.microphone.disabled = Boolean(session);
  ui.model.disabled = Boolean(session);
  ui["list-mics"].disabled = Boolean(session);
  ui["open-settings"].disabled = Boolean(session);
  const action = session ? "Ferma trascrizione" : "Avvia trascrizione";
  ui.toggle.setAttribute("aria-label", action);
  ui.toggle.title = action;
  ui.toggle.dataset.state = session?.recording && !session.stopping ? "recording" : session ? "pending" : "idle";
  ui.toggle.disabled = Boolean(session?.stopping) || !ui.model.value || !navigator.mediaDevices;
}

function releaseAudio(session) {
  session.source?.disconnect();
  session.worklet?.disconnect();
  session.stream?.getTracks().forEach((track) => track.stop());
  if (session.audio.state !== "closed") session.audio.close().catch(() => {});
}

function finish(session, message, error = false) {
  if (active !== session) return;
  active = undefined;
  clearTimeout(session.flushTimer);
  session.socket?.close();
  releaseAudio(session);
  clearPartial(session);
  closeSegment(session, session.lastFinalTime);
  ui.empty.hidden = ui.segments.childElementCount > 0;
  setSessionControls();
  showStatus(message, error);
}

function scrollTranscript() {
  const panel = ui["transcript-scroll"];
  panel.scrollTop = panel.scrollHeight;
}

function openSegment(session) {
  const row = document.createElement("li");
  const content = document.createElement("span");
  content.className = "segment-text";
  const duration = document.createElement("span");
  duration.className = "duration";
  row.append(content, duration);
  ui.segments.append(row);
  session.segment = { row, content, duration };
  return session.segment;
}

function appendFragment(segment, text, provisional = false) {
  const fragment = document.createElement("span");
  fragment.className = provisional ? "fragment partial" : "fragment";
  fragment.textContent = text;
  segment.content.append(fragment);
  return fragment;
}

function clearPartial(session) {
  if (!session.partial) return;
  session.partial.remove();
  session.partial = undefined;
  if (!session.segment.content.childElementCount) {
    session.segment.row.remove();
    session.segment = undefined;
  }
}

function showPartial(session, text) {
  if (text.trim()) {
    const segment = session.segment || openSegment(session);
    const committed = segment.content.childElementCount - (session.partial ? 1 : 0);
    const value = committed ? text : text.trimStart();
    if (session.partial) session.partial.textContent = value;
    else session.partial = appendFragment(segment, value, true);
  } else {
    clearPartial(session);
  }
  ui.empty.hidden = ui.segments.childElementCount > 0;
  scrollTranscript();
}

function closeSegment(session, end) {
  if (!session.segment) return;
  const { duration } = session.segment;
  if (end !== undefined) {
    const elapsed = Math.max(0, end - (session.segmentStart ?? end));
    duration.textContent = `≈ ${durationFormat.format(elapsed / 1000)} s`;
    duration.title = "Durata stimata del segmento";
    session.segmentStart = end;
  }
  session.lastSegment = session.segment;
  session.segment = undefined;
}

function appendFinalPiece(session, text) {
  if (!text.trim()) return;
  // A separate punctuation tail can still belong to an already closed segment.
  if (!session.segment && session.lastSegment && /^[ 	]*[.!?…。！？]+["'»”’)\]}]*[ 	]*$/u.test(text)) {
    appendFragment(session.lastSegment, text.trimStart());
    return;
  }
  if (session.segment) appendFragment(session.segment, text);
  else appendFragment(openSegment(session), text.trimStart());
}

const sentenceMarks = /[.!?…。！？]+["'»”’)\]}]*|\r?\n/gu;
const terminalMarks = /[!?。！？\n]/u;
const titleAbbreviation = /(?:^|[^\p{L}\p{N}])(?:dott(?:\.ssa)?|prof(?:\.ssa)?|sig(?:\.(?:ra|na))?|ing|avv|dr|mr|mrs|ms)$/iu;

function addFinal(session, text, now) {
  clearPartial(session);
  if (text && session.pendingNumericPeriod !== undefined) {
    // The following packet distinguishes a decimal continuation from a sentence end.
    if (!/^\p{Nd}/u.test(text)) closeSegment(session, session.pendingNumericPeriod);
    session.pendingNumericPeriod = undefined;
  }
  const from = session.lastFinalTime ?? session.segmentStart ?? now;
  let used = 0;
  // Kroko can emit the end of one sentence at the start of the next packet.
  // Leave native spacing inside a row intact so split words join correctly.
  for (const boundary of text.matchAll(sentenceMarks)) {
    const mark = boundary[0];
    const end = boundary.index + mark.length;
    const lineBreak = mark.endsWith("\n");
    if (!terminalMarks.test(mark) && end < text.length && !/\s/u.test(text[end])) continue;

    const endTime = from + (now - from) * end / text.length;
    if (mark === ".") {
      const prefix = (session.segment?.content.textContent ?? "") + text.slice(used, boundary.index);
      if (titleAbbreviation.test(prefix)) continue;
      if (end === text.length && /\p{Nd}$/u.test(prefix)) {
        session.pendingNumericPeriod = endTime;
        continue;
      }
    }
    appendFinalPiece(session, text.slice(used, lineBreak ? boundary.index : end));
    closeSegment(session, endTime);
    used = end;
  }
  appendFinalPiece(session, text.slice(used));
  if (text.trim()) session.lastFinalTime = now;
  ui.empty.hidden = ui.segments.childElementCount > 0;
  scrollTranscript();
}

async function startCapture(session, rate) {
  if (session.audio.sampleRate !== rate) throw new Error(`Il browser deve supportare l’audio a ${rate} Hz.`);
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: {
      ...(session.microphone && { deviceId: { exact: session.microphone } }),
      channelCount: 1,
      echoCancellation: false,
      noiseSuppression: false,
      autoGainControl: false,
    },
  });
  if (active !== session || session.stopping) {
    stream.getTracks().forEach((track) => track.stop());
    return;
  }
  session.stream = stream;
  stream.getAudioTracks()[0].addEventListener("ended", () => {
    if (active === session && !session.stopping) stop(session);
  });
  await session.audio.audioWorklet.addModule("pcm-worklet.js");
  if (active !== session || session.stopping) return;
  session.source = session.audio.createMediaStreamSource(stream);
  session.worklet = new AudioWorkletNode(session.audio, "pcm-source", { outputChannelCount: [1] });
  session.worklet.port.onmessage = ({ data }) => {
    if (data === "flushed") {
      session.flushed?.();
      return;
    }
    if (active !== session || session.socket.readyState !== WebSocket.OPEN) return;
    if (session.socket.bufferedAmount > 640000) {
      finish(session, "Il recognizer non riesce a ricevere l’audio in tempo reale.", true);
      return;
    }
    session.segmentStart ??= performance.now();
    session.socket.send(data);
  };
  session.source.connect(session.worklet);
  session.worklet.connect(session.audio.destination);
  session.recording = true;
  setSessionControls(session);
  showStatus("Trascrizione in corso");
}

async function start() {
  let session;
  try {
    const audio = new AudioContext({ sampleRate: audioRate });
    session = { audio, microphone: ui.microphone.value };
    active = session;
    setSessionControls(session);
    showStatus("Apertura della sessione…");
    await audio.resume();
    await persistSelection();
    if (active !== session) return;
    const url = new URL("/api/stream", location.href);
    url.protocol = "ws:";
    session.socket = new WebSocket(url);
    session.socket.onmessage = async ({ data }) => {
      if (active !== session) return;
      const event = JSON.parse(data);
      try {
        switch (event.type) {
          case "download": {
            const count = (event.downloaded || 0) / 1048576;
            const size = event.total > 0 ? ` / ${Math.round(event.total / 1048576)} MiB` : " MiB";
            showStatus(`Scaricamento del modello · ${Math.floor(count)}${size}`);
            break;
          }
          case "loading":
            showStatus("Caricamento del modello…");
            break;
          case "ready":
            await startCapture(session, event.rate);
            break;
          case "partial":
            showPartial(session, event.text || "");
            break;
          case "final":
            addFinal(session, event.text || "", performance.now());
            break;
          case "done":
            finish(session, "Trascrizione terminata");
            break;
          case "error":
            finish(session, event.message, true);
            break;
        }
      } catch (error) {
        finish(session, error.message, true);
      }
    };
    session.socket.onclose = () => finish(session, "Connessione alla demo chiusa. Verifica che il server sia attivo e che ci sia una sola sessione.", true);
  } catch (error) {
    if (session) finish(session, error.message, true);
    else showStatus(error.message, true);
  }
}

async function stop(session) {
  session.stopping = true;
  setSessionControls(session);
  if (!session.worklet || session.socket?.readyState !== WebSocket.OPEN) {
    finish(session, "Trascrizione fermata");
    return;
  }
  showStatus("Completamento dell’ultimo frammento…");
  session.source.disconnect();
  await new Promise((resolve) => {
    const timer = setTimeout(resolve, 250);
    session.flushed = () => {
      clearTimeout(timer);
      resolve();
    };
    session.worklet.port.postMessage("flush");
  });
  if (active !== session) return;
  releaseAudio(session);
  session.socket.send("stop");
  session.flushTimer = setTimeout(() => finish(session, "Tempo di attesa del risultato finale scaduto.", true), 12000);
}

async function openFile(name) {
  const revision = ++editorRequest;
  loadedFile = undefined;
  ui["config-text"].value = "";
  ui["config-text"].disabled = true;
  ui["save-config"].disabled = true;
  showConfigStatus("Lettura del file…");
  try {
    const raw = await readFile(name);
    if (editorRequest !== revision) return;
    originalJSON = raw;
    loadedFile = name;
    ui["config-text"].value = raw;
    ui["config-text"].disabled = false;
    showConfigStatus("");
  } catch (error) {
    if (editorRequest === revision) showConfigStatus(error.message, true);
  }
}

ui.toggle.addEventListener("click", () => active ? stop(active) : start());
ui.model.addEventListener("change", () => persistSelection().catch((error) => showStatus(error.message, true)));
ui.microphone.addEventListener("change", () => persistSelection().catch((error) => showStatus(error.message, true)));
ui["list-mics"].addEventListener("click", async () => {
  ui["list-mics"].disabled = true;
  ui.toggle.disabled = true;
  try {
    const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    stream.getTracks().forEach((track) => track.stop());
    await listMicrophones();
    showStatus("Microfoni aggiornati");
  } catch (error) {
    showStatus(error.message, true);
  } finally {
    setSessionControls(active);
  }
});
navigator.mediaDevices?.addEventListener("devicechange", () => {
  if (!active && preferences) listMicrophones().catch((error) => showStatus(error.message, true));
});

ui["open-settings"].addEventListener("click", async () => {
  ui.settings.showModal();
  await prefsWrite.catch(() => {});
  if (ui.settings.open) await openFile(ui["config-file"].value);
});
ui["config-file"].addEventListener("change", () => {
  if (loadedFile && ui["config-text"].value !== originalJSON && !confirm("Scartare le modifiche a questo file?")) {
    ui["config-file"].value = loadedFile;
    return;
  }
  openFile(ui["config-file"].value);
});
ui["config-text"].addEventListener("input", () => {
  ui["save-config"].disabled = !loadedFile || ui["config-text"].value === originalJSON;
});
ui["save-config"].addEventListener("click", async () => {
  const name = loadedFile;
  const value = ui["config-text"].value;
  ui["save-config"].disabled = true;
  ui["config-file"].disabled = true;
  ui["config-text"].disabled = true;
  try {
    JSON.parse(value);
    originalJSON = await writeFile(name, value);
    ui["config-text"].value = originalJSON;
    if (name === prefsFile) await refreshPreferences();
    showConfigStatus("Salvato");
  } catch (error) {
    showConfigStatus(error.message, true);
  } finally {
    ui["config-file"].disabled = false;
    ui["config-text"].disabled = false;
    ui["save-config"].disabled = ui["config-text"].value === originalJSON;
  }
});
ui.settings.addEventListener("close", () => { editorRequest++; });

initialize();
