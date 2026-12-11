import { buildArguments, disableArgument, knownOptions, moduleGroups, unavailableOptions, versions } from "./catalog.js";
const { minigame } = await fetch(new URL("./minigame.json", import.meta.url)).then(response => response.json());

document.addEventListener("contextmenu", (event) => event.preventDefault());

const defaults = [
  { id: "2d", name: "2D 轻量版", version: "4.6.stable", target: "template_release",
    output: "", disabled: ["disable_3d", "disable_advanced_gui", "astcenc", "tinyexr", "mp3", "theora", "enet", "multiplayer"] },
  { id: "full", name: "完整功能版", version: "4.5.1.stable", target: "template_release", output: "", disabled: [] },
  { id: "network", name: "联网测试版", version: "4.6.stable", target: "template_debug", output: "", disabled: [] },
];

const storageKey = "godot-template-builder.profiles.v1";
const byID = (id) => document.getElementById(id);
const drafts = new Map();
const versionField = byID("engine-version");
const targetField = byID("build-target");
const exportField = byID("export-target");
const nameField = byID("profile-name");
const outputField = byID("output-dir");
const searchField = byID("search");
const trimmedField = byID("trimmed");
const profileList = byID("profile-list");
const grid = byID("module-grid");
const status = byID("status");
const dialog = byID("build-dialog");
const deleteDialog = byID("delete-dialog");

let profiles = structuredClone(defaults);
let profile;
let toolchainCheck = 0;
let installRequest = null;
let toolchainReady = false;
let buildRunning = false;
let buildStarting = false;
let buildPoll = null;
let buildPollTimer;
let lastBuild = null;
let buildFailureShown = false;
const installButton = byID("install-tools");
const buildButton = byID("start-build");
const downloadDetails = byID("tool-download");
const toolchainLabel = byID("toolchain-status");

function setStatus(message, error = false) {
  status.textContent = message;
  status.classList.toggle("error", error);
  if (message) status.title = message;
  else status.removeAttribute("title");
}

function validate(data) {
  const format = data?.format ?? "web";
  const minigameDisabled = data?.minigameDisabled ?? [];
  if (!data || typeof data.name !== "string" || !data.name.trim() || data.name.length > 80 ||
      !versions.includes(data.version) || !["template_release", "template_debug"].includes(data.target) ||
      !["web", "minigame"].includes(format) ||
      !Array.isArray(minigameDisabled) || !minigameDisabled.every(key => knownOptions.has(key)) ||
      !Array.isArray(data.disabled) || !data.disabled.every((key) => knownOptions.has(key))) {
    throw new Error("配置包含无效的版本、构建类型或裁剪选项");
  }
  return {
    name: data.name.trim(), version: data.version, target: data.target, format,
    minigameDisabled: [...new Set(minigameDisabled.filter(key => !minigame.disabled.includes(key)))],
    disabled: [...new Set(data.disabled)], output: typeof data.output === "string" ? data.output : "",
  };
}

function persist(next, activeID) {
  localStorage.setItem(storageKey, JSON.stringify({ profiles: next, activeID }));
  profiles = next;
}

function load() {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey));
    if (Array.isArray(saved?.profiles)) {
      const imported = saved.profiles.map((item) => ({ ...validate(item), id: item.id }));
      const ids = imported.map(({ id }) => id);
      if (ids.some((id) => typeof id !== "string" || !id) || new Set(ids).size !== ids.length) {
        throw new Error("配置编号无效");
      }
      profiles = imported;
      return saved.activeID;
    }
  } catch {
    setStatus("无法读取已保存的配置，已载入示例");
  }
  return profiles[0].id;
}

function selectProfile(id) {
  const saved = profiles.find((item) => item.id === id) ?? profiles[0];
  byID("delete-profile").disabled = !saved;
  byID("editor").hidden = !saved;
  byID("empty-state").hidden = Boolean(saved);
  if (!saved) {
    profile = null;
    renderProfiles();
    return;
  }
  profile = drafts.get(saved.id) ?? {
    ...structuredClone(saved), format: saved.format ?? "web", minigameDisabled: saved.minigameDisabled?.slice() ?? [],
  };
  nameField.value = profile.name;
  renderBuildSettings();
  outputField.value = profile.output;
  renderProfiles();
  renderModules();
  refreshToolchain();
}

function renderBuildSettings() {
  const isMinigame = profile.format === "minigame";
  exportField.value = profile.format;
  versionField.replaceChildren(...versions.map(version => new Option(version, version)));
  versionField.value = profile.version;
  targetField.disabled = isMinigame;
  targetField.value = isMinigame ? "template_release" : profile.target;
  byID("minigame-settings").hidden = !isMinigame;
}

async function refreshToolchain() {
  const request = ++toolchainCheck;
  const panel = byID("toolchain");
  const label = toolchainLabel;
  const details = byID("toolchain-versions");
  panel.dataset.ready = "false";
  toolchainReady = false;
  panel.dataset.installing = String(Boolean(installRequest));
  panel.title = "";
  updateBuildButton();
  installButton.disabled = true;
  installButton.hidden = false;
  installButton.textContent = installRequest ? "安装中…" : "安装";
  details.textContent = "Python · SCons · Emscripten";
  details.hidden = Boolean(installRequest);
  if (installRequest) return;
  downloadDetails.hidden = true;
  if (!window.mygo) {
    label.textContent = "请在桌面应用中安装编译工具";
    return;
  }
  label.textContent = "正在检查编译工具";
  try {
    const tools = await window.mygo.call("Desktop.CheckToolchain", profile.version);
    if (request !== toolchainCheck) return;
    panel.dataset.ready = String(tools.ready);
    label.textContent = tools.ready ? "编译工具就绪" : "编译工具未安装或不完整";
    panel.title = tools.detail;
    toolchainReady = tools.ready;
    updateBuildButton();
    installButton.hidden = tools.ready;
    installButton.disabled = tools.ready;
    const requiredSDK = `Emscripten ${tools.emscripten}`;
    details.textContent = tools.ready ? `${tools.python} · SCons ${tools.scons} · ${requiredSDK}` : `需要 ${requiredSDK}`;
  } catch (error) {
    if (request !== toolchainCheck) return;
    label.textContent = "无法检查编译工具";
    panel.title = error instanceof Error ? error.message : String(error);
    installButton.disabled = false;
  }
}

function formatDownloadBytes(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${(bytes / 1024 ** 2).toFixed(1)} MiB`;
}

function renderInstallProgress({ phase, tool, downloaded, total, bytesPerSecond }) {
  const labels = {
    preparing: "正在准备编译工具",
    connecting: `正在连接下载源 · ${tool}`,
    downloading: `正在下载 ${tool}`,
    verifying: `正在校验 ${tool}`,
    extracting: `正在解压 ${tool}`,
    checking: `正在检查 ${tool}`,
  };
  if (!labels[phase]) return;
  if (toolchainLabel.textContent !== labels[phase]) toolchainLabel.textContent = labels[phase];
  downloadDetails.hidden = phase !== "downloading";
  if (downloadDetails.hidden) return;
  const progress = total > 0
    ? `${Math.min(100, Math.floor(downloaded * 100 / total))}% · ${formatDownloadBytes(downloaded)} / ${formatDownloadBytes(total)}`
    : `已下载 ${formatDownloadBytes(downloaded)}`;
  downloadDetails.textContent = `· ${progress} · ${formatDownloadBytes(bytesPerSecond)}/s`;
}

async function pollInstallProgress(request) {
  try {
    const progress = await window.mygo.call("Desktop.ToolchainInstallProgress");
    if (installRequest === request) renderInstallProgress(progress);
  } catch {
    // The installation request reports terminal errors independently.
  }
  if (installRequest === request) setTimeout(() => pollInstallProgress(request), 400);
}

async function installTools() {
  if (installRequest || !profile || !window.mygo) return;
  const version = profile.version;
  const request = {};
  installRequest = request;
  setStatus("");
  toolchainLabel.textContent = "正在准备编译工具";
  refreshToolchain();
  try {
    const installation = window.mygo.call("Desktop.InstallToolchain", version);
    pollInstallProgress(request);
    await installation;
  } catch (error) {
    setStatus(error instanceof Error ? error.message : String(error), true);
  } finally {
    installRequest = null;
    downloadDetails.hidden = true;
    if (profile) await refreshToolchain();
  }
}

installButton.onclick = installTools;

function renderProfiles() {
  profileList.replaceChildren(...profiles.map((saved) => {
    const item = drafts.get(saved.id) ?? saved;
    const button = document.createElement("button");
    button.type = "button";
    button.className = "profile-row";
    if (item.id === profile?.id) button.setAttribute("aria-current", "true");
    const name = document.createElement("strong");
    name.textContent = item.name.trim() || "未命名配置";
    const note = document.createElement("small");
    note.textContent = `${item.version} · ${item.format === "minigame" ? "Minigame" : "Web"}${drafts.has(item.id) ? " · 未保存" : ""}`;
    button.append(name, note);
    button.onclick = () => {
      setStatus("");
      selectProfile(item.id);
    };
    return button;
  }));
}

function markChanged() {
  drafts.set(profile.id, profile);
  setStatus("");
  renderProfiles();
}

function checkbox(text, name = text) {
  const label = document.createElement("label");
  label.className = "check";
  const input = document.createElement("input");
  input.type = "checkbox";
  input.setAttribute("aria-label", name);
  label.append(input, document.createTextNode(text));
  return { label, input };
}

function renderModules(focusOption) {
  const query = searchField.value.trim().toLowerCase();
  const visible = new Map();
  const isMinigame = profile.format === "minigame";
  const selected = isMinigame ? profile.minigameDisabled : profile.disabled;
  const locked = new Set(isMinigame ? minigame.disabled : []);
  const disabled = new Set([...selected, ...locked]);
  const groups = moduleGroups(profile.version);
  if (isMinigame) groups.push(["设备", [["camera", "摄像头", "CameraServer 设备输入"]]]);
  const items = groups.flatMap(([, options]) => options);
  const trimmedCount = items.filter(([key]) => disabled.has(key)).length;
  byID("module-count").textContent = `${items.length} 项 · 裁剪 ${trimmedCount} 项`;
  const unavailable = unavailableOptions(profile.version, selected);
  const warning = byID("unavailable-options");
  warning.hidden = unavailable.length === 0;
  warning.textContent = `当前版本跳过以下裁剪项，配置会保留原设置：${unavailable.join("、")}`;
  grid.replaceChildren();
  for (const [title, options] of groups) {
    const matches = options.filter(([key, label]) =>
      (!trimmedField.checked || disabled.has(key)) &&
      (!query || `${title} ${label} ${key}`.toLowerCase().includes(query)));
    if (!matches.length) continue;

    const section = document.createElement("section");
    section.className = "module-group";
    const header = document.createElement("h3");
    const groupCheck = checkbox(title, `切换${title}中显示的模块`);
    const editable = matches.filter(([key]) => !locked.has(key));
    const enabledCount = editable.filter(([key]) => !disabled.has(key)).length;
    groupCheck.input.disabled = editable.length === 0;
    groupCheck.input.checked = editable.length > 0 && enabledCount === editable.length;
    groupCheck.input.indeterminate = enabledCount > 0 && enabledCount < editable.length;
    groupCheck.input.onchange = () => {
      for (const [key] of editable) setModule(key, groupCheck.input.checked);
      markChanged();
      renderModules(title);
    };
    visible.set(title, groupCheck.input);
    header.append(groupCheck.label);
    section.append(header);
    const list = document.createElement("div");
    list.className = "module-options";

    for (const [key, name, description] of matches) {
      const item = checkbox(name);
      item.input.disabled = locked.has(key);
      item.label.title = [description, item.input.disabled ? "Minigame 固定关闭" : "",
        `裁剪参数：${disableArgument(key, profile.version)}`].filter(Boolean).join("\n");
      item.input.checked = !disabled.has(key);
      item.input.onchange = () => {
        setModule(key, item.input.checked);
        markChanged();
        renderModules(key);
      };
      visible.set(key, item.input);
      list.append(item.label);
    }
    section.append(list);
    grid.append(section);
  }
  byID("no-modules").hidden = grid.childElementCount > 0;
  if (focusOption) (visible.get(focusOption) ?? trimmedField).focus();
}

function setModule(key, enabled) {
  if (profile.format === "minigame" && minigame.disabled.includes(key)) return;
  const field = profile.format === "minigame" ? "minigameDisabled" : "disabled";
  if (enabled) profile[field] = profile[field].filter(option => option !== key);
  else if (!profile[field].includes(key)) profile[field].push(key);
}

function addProfile(data, notice) {
  const next = { ...validate(data), id: crypto.randomUUID() };
  persist([...profiles, next], next.id);
  selectProfile(next.id);
  setStatus(notice);
}

function run(action) {
  return async () => {
    try {
      await action();
    } catch (error) {
      const target = profile ? status : byID("empty-status");
      target.textContent = error instanceof Error ? error.message : String(error);
    }
  };
}

function updateBuildButton() {
  buildButton.disabled = !toolchainReady || buildRunning || buildStarting;
  buildButton.textContent = buildRunning ? "构建中…" : "开始构建";
}

function buildLogText(build) {
  if (!build) return "暂无构建记录";
  return [build.stage, build.error, build.output, build.logPath && `日志文件 ${build.logPath}`, build.log]
    .filter(Boolean).join("\n\n") || "暂无构建记录";
}

function renderBuildLog(build) {
  const body = byID("dialog-body");
  const text = buildLogText(build);
  if (body.textContent === text) return;
  const follow = body.scrollHeight - body.scrollTop - body.clientHeight < 16;
  body.textContent = text;
  if (follow) body.scrollTop = body.scrollHeight;
}

function showBuildLog() {
  byID("dialog-title").textContent = "构建日志";
  renderBuildLog(lastBuild);
  if (!dialog.open) dialog.showModal();
  if (window.mygo) pollBuild();
}

function displayBuild(build, showStatus) {
  lastBuild = build;
  buildRunning = build.running;
  if (build.running) buildFailureShown = false;
  updateBuildButton();
  if (showStatus && build.stage) {
    const message = [build.stage, build.error || build.output].filter(Boolean).join(" · ");
    setStatus(message, Boolean(build.error) && !build.running);
  }
  if (dialog.open) {
    renderBuildLog(build);
  } else if (build.error && !build.running && !buildFailureShown) {
    buildFailureShown = true;
    showBuildLog();
  }
}

async function pollBuild() {
  if (buildPoll) return buildPoll;
  clearTimeout(buildPollTimer);
  buildPoll = (async () => {
    try {
      const build = await window.mygo.call("Desktop.BuildStatus", dialog.open);
      displayBuild(build, !buildStarting);
    } catch (error) {
      setStatus(error instanceof Error ? error.message : String(error), true);
    } finally {
      if (buildRunning || dialog.open) buildPollTimer = setTimeout(pollBuild, 750);
    }
  })();
  try {
    await buildPoll;
  } finally {
    buildPoll = null;
  }
}

nameField.oninput = () => { profile.name = nameField.value; markChanged(); };
exportField.onchange = () => {
  profile.format = exportField.value;
  renderBuildSettings();
  markChanged();
  renderModules();
  refreshToolchain();
};
versionField.onchange = () => {
  profile.version = versionField.value;
  markChanged();
  renderModules();
  refreshToolchain();
};
targetField.onchange = () => { profile.target = targetField.value; markChanged(); };
outputField.oninput = () => { profile.output = outputField.value; markChanged(); };
searchField.oninput = () => renderModules();
trimmedField.onchange = () => renderModules();

byID("new-profile").onclick = run(() => {
  addProfile({ ...defaults[1], name: "新建配置", version: profile?.version ?? versions[0], format: profile?.format }, "");
  nameField.focus();
  nameField.select();
});
byID("delete-profile").onclick = () => {
  const name = profile.name.trim() || "未命名配置";
  byID("delete-description").textContent = `确定删除「${name}」？删除后无法恢复这份配置。`;
  byID("delete-error").hidden = true;
  deleteDialog.showModal();
};
byID("confirm-delete").onclick = () => {
  const id = profile.id;
  const index = profiles.findIndex((item) => item.id === id);
  const remaining = profiles.filter((item) => item.id !== id);
  const nextID = remaining[index]?.id ?? remaining[index - 1]?.id ?? null;
  try {
    persist(remaining, nextID);
  } catch (error) {
    const message = byID("delete-error");
    message.textContent = `无法删除配置：${error.message}`;
    message.hidden = false;
    return;
  }
  drafts.delete(id);
  deleteDialog.close();
  selectProfile(nextID);
  const notice = profile ? status : byID("empty-status");
  notice.textContent = "配置已删除";
  (profile ? profileList.querySelector("[aria-current]") : byID("new-profile")).focus();
};
byID("save").onclick = run(() => {
  const updated = { ...validate(profile), id: profile.id };
  persist(profiles.map((item) => item.id === updated.id ? updated : item), updated.id);
  drafts.delete(updated.id);
  selectProfile(updated.id);
  setStatus("配置已保存");
});
byID("browse").onclick = run(async () => {
  if (!window.mygo) {
    outputField.focus();
    setStatus("可输入路径，桌面应用支持打开文件夹选择器");
    return;
  }
  const directory = await window.mygo.call("Desktop.ChooseOutput");
  if (directory) {
    profile.output = directory;
    outputField.value = directory;
    markChanged();
  }
});
const fileField = byID("import-file");
byID("import").onclick = () => fileField.click();
fileField.onchange = run(async () => {
  const file = fileField.files[0];
  fileField.value = "";
  if (file) addProfile(JSON.parse(await file.text()), "配置已导入");
});
byID("export").onclick = run(() => {
  const { output: localOutput, ...portable } = validate(profile);
  const url = URL.createObjectURL(new Blob([JSON.stringify(portable, null, 2)], { type: "application/json" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = "godot-template-config.json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
});
byID("show-log").onclick = showBuildLog;
buildButton.onclick = run(async () => {
  if (buildButton.disabled) return;
  const selectedProfile = profile;
  const plan = validate(selectedProfile);
  buildStarting = true;
  buildFailureShown = false;
  updateBuildButton();
  setStatus("");
  try {
    if (!plan.output.trim()) {
      plan.output = await window.mygo.call("Desktop.ChooseOutput");
      if (!plan.output) return;
      if (profile === selectedProfile) {
        profile.output = plan.output;
        outputField.value = plan.output;
        markChanged();
      }
    }
    const target = plan.format === "minigame" ? "template_release" : plan.target;
    const disabled = plan.format === "minigame" ? plan.minigameDisabled : plan.disabled;
    const options = buildArguments(plan.version, target, disabled).slice(2);
    await window.mygo.call("Desktop.StartBuild", { version: plan.version, format: plan.format, target, output: plan.output, options });
    buildRunning = true;
    setStatus("正在准备构建");
    if (buildPoll) await buildPoll;
    buildRunning = true;
    pollBuild();
  } finally {
    buildStarting = false;
    updateBuildButton();
  }
});

selectProfile(load());
if (window.mygo) pollBuild();
