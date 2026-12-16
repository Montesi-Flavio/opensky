import {
  app,
  BrowserWindow,
  clipboard,
  globalShortcut,
  ipcMain,
  Menu,
  nativeImage,
  powerSaveBlocker,
  screen,
  session,
  shell,
  Tray,
} from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import { SidecarClient } from './sidecar';
import { SecretStore } from './secrets';
import { resolveSidecarBinary, resolveWhisperPaths } from './platform';
import { loadDevEnv } from './env';
import { OverlayManager } from './overlay';
import { ConfirmPillManager, type ConfirmPillAnchor } from './confirmPill';
import {
  buildSettingsSnapshot,
  buildSidecarArgs,
  loadSettingsFile,
  saveSettingsFile,
  validateRawSettings,
} from './settings';
import { IPC } from '../shared/ipc';
import type { AppSettings, SaveSecretUpdate, SettingsSaveProgress, SettingsSnapshot } from '../shared/settings';
import type { BarApproval, BarPhase, BarResult, BarState, ConsoleSection } from '../shared/bar';
import { describeApprovalAction, describeToolCall } from '../shared/runModel';
import { pttShortcutLabel } from '../shared/platform';
import { CONFIRM_PILL_DEFAULT_MS } from '../shared/pill';
import type {
  ConfirmResult,
  ConfigView,
  LiveEvent,
  LiveProvidersResult,
  LiveStartParams,
  LiveStartResult,
  LiveStopResult,
  ModelCheckResult,
  PingResult,
  PreviewCancelResult,
  PreviewEndPayload,
  PreviewEventPayload,
  PreviewStartResult,
  PttEvent,
  RunEvent,
  RunGetResult,
  RunListResult,
  RunsClearResult,
  SidecarState,
  SidecarStatus,
  StopResult,
  SubmitResult,
  VoiceCancelResult,
  VoiceEvent,
  VoiceStartResult,
  VoiceStopResult,
  VoiceState,
} from '../shared/rpc';

const RUNNING_STATES = new Set<SidecarState>(['planning', 'executing', 'reviewing']);
const EXTERNAL_LINK_HOSTS = new Set([
  'icodehq.vercel.app',
  'github.com',
  'bailian.console.aliyun.com',
  'help.aliyun.com',
  'aistudio.google.com',
]);
const BAR_WIDTH = 560;
const BAR_INITIAL_HEIGHT = 120;
const BAR_MIN_HEIGHT = 64;
const BAR_MAX_HEIGHT = 260;
const BAR_RESULT_HOLD_MS = 6000;

interface RuntimeState {
  voiceState: VoiceState;
  transcript?: string;
  voiceError?: string;
  taskState: SidecarState | 'idle';
  currentStep?: string;
  approvalPending: number;
  approvalName?: string;
  approval?: BarApproval;
  error?: string;
  sidecarAlive: boolean;
  sidecarMessage?: string;
  taskStartedAt?: number;
  result?: BarResult;
}

let mainWindow: BrowserWindow | null = null;
let barWindow: BrowserWindow | null = null;
let onboardingWindow: BrowserWindow | null = null;
let onboardingFirstRun = false;
let onboardingCompleted = false;
let tray: Tray | null = null;
let client: SidecarClient | null = null;
let dataDir = '';
let settingsFile = '';
let secretStore: SecretStore | null = null;
let currentSettings: AppSettings;
let quitting = false;
let trayHintShown = false;
let lastStatus: SidecarStatus = { alive: false, message: 'starting sidecar…' };
let powerBlockerId: number | null = null;
let resultTimer: NodeJS.Timeout | null = null;
let sidecarConfig: ConfigView | null = null;
let configRefreshPending = false;

interface DesktopRect {
  x?: number;
  y?: number;
  width: number;
  height: number;
}

interface DesktopWindowInfo {
  id: string;
  title?: string;
  rect?: DesktopRect;
  dpiScale?: number;
}

const runtime: RuntimeState = {
  voiceState: 'idle',
  taskState: 'idle',
  approvalPending: 0,
  sidecarAlive: false,
  sidecarMessage: 'starting sidecar…',
};

let previousWindowId: string | null = null;
let activeWindowInfo: DesktopWindowInfo | null = null;
let activeWindowPollTimer: NodeJS.Timeout | null = null;
let activeWindowPollInFlight = false;
let barClickThrough = false;
let barSuppressedForAction = false;
let barSuppressedWasVisible = false;
let barSuppressTimer: NodeJS.Timeout | null = null;
let overlayManager: OverlayManager | null = null;
let overlayMarkCounter = 0;
const toolOverlayMarks = new Map<string, string>();
const overlayClearTimers = new Map<string, NodeJS.Timeout>();
let confirmPillManager: ConfirmPillManager | null = null;
const confirmRequests = new Map<string, Promise<ConfirmResult>>();
let previewSource: 'onboarding' | null = null;
let previewWindowInfo: DesktopWindowInfo | null = null;
let previewOverlayMarkId: string | null = null;
let activeDryRunPreviewId: string | null = null;
let previewEpoch = 0;
let setupVoiceSessionId: string | null = null;

app.commandLine.appendSwitch('autoplay-policy', 'no-user-gesture-required');

function contentProtectionEnabled(): boolean {
  if (process.env.ICODE_DIVE_DISABLE_CONTENT_PROTECTION === '1') {
    return false;
  }
  return currentSettings ? currentSettings.contentProtection !== false : true;
}

function applyContentProtection(enabled: boolean): void {
  for (const window of [mainWindow, barWindow]) {
    if (!window || window.isDestroyed()) {
      continue;
    }
    try {
      window.setContentProtection(enabled);
    } catch {
      // Content protection is best-effort across platforms.
    }
  }
  overlayManager?.setContentProtection(enabled);
  confirmPillManager?.setContentProtection(enabled);
}

function pathOptions() {
  return {
    isPackaged: app.isPackaged,
    resourcesPath: process.resourcesPath,
    appPath: app.getAppPath(),
    env: process.env,
  };
}

function resolveIconPath(): string | undefined {
  const candidates = app.isPackaged
    ? [path.join(process.resourcesPath, 'icon.png')]
    : [
        path.resolve(app.getAppPath(), '..', 'assets', 'logo', 'opensky-icon.png'),
        path.resolve(app.getAppPath(), '..', 'assets', 'logo', 'opensky-avatar.png'),
      ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }
  return undefined;
}

function isTaskActive(): boolean {
  return RUNNING_STATES.has(runtime.taskState as SidecarState);
}

function consoleIsVisible(): boolean {
  return Boolean(mainWindow && !mainWindow.isDestroyed() && mainWindow.isVisible());
}


function deriveBarPhase(): BarPhase {
  if (!runtime.sidecarAlive) {
    return 'offline';
  }
  if (runtime.voiceState === 'listening') {
    return 'listening';
  }
  if (runtime.voiceState === 'processing') {
    return 'transcribing';
  }
  if (runtime.taskState === 'planning' || runtime.taskState === 'executing') {
    return 'working';
  }
  if (runtime.taskState === 'reviewing' || runtime.approvalPending > 0) {
    return 'reviewing';
  }
  if (runtime.result) {
    return runtime.result.kind;
  }
  return 'idle';
}

function buildBarState(): BarState {
  const model =
    sidecarConfig?.model?.trim() ||
    currentSettings?.model?.trim() ||
    currentSettings?.provider ||
    'mock';
  const policy = sidecarConfig?.policy?.trim() || currentSettings?.policy || 'review';
  return {
    phase: deriveBarPhase(),
    sidecarAlive: runtime.sidecarAlive,
    sidecarMessage: runtime.sidecarMessage,
    voice: {
      state: runtime.voiceState,
      transcript: runtime.transcript,
      error: runtime.voiceError,
    },
    task: {
      state: runtime.taskState,
      currentStep: runtime.currentStep,
      startedAt: runtime.taskStartedAt,
      durationMs: runtime.result?.durationMs,
      approvalPending: runtime.approvalPending,
      approvalName: runtime.approvalName,
      approval: runtime.approval,
      error: runtime.error,
      summary: runtime.result?.message,
    },
    identity: {
      model,
      policy,
      shortcut: pttShortcutLabel(process.platform),
    },
    autoSubmitVoice: currentSettings?.autoSubmitVoice ?? true,
    result: runtime.result,
    updatedAt: Date.now(),
  };
}

function sendBarState(): void {
  if (!barWindow || barWindow.isDestroyed()) {
    return;
  }
  const state = buildBarState();
  if (state.phase !== 'working' && barClickThrough) {
    setBarClickThrough(false);
  }
  barWindow.webContents.send(IPC.BAR_STATE, state);
}

function clearResultTimer(): void {
  if (resultTimer) {
    clearTimeout(resultTimer);
    resultTimer = null;
  }
}

function scheduleResultClear(): void {
  clearResultTimer();
  resultTimer = setTimeout(() => {
    resultTimer = null;
    if (!runtime.result || runtime.result.kind === 'error') {
      return;
    }
    runtime.result = undefined;
    runtime.error = undefined;
    runtime.taskStartedAt = undefined;
    runtime.taskState = 'idle';
    sendBarState();
    updateTrayMenu();
  }, BAR_RESULT_HOLD_MS);
}

function dismissResult(): void {
  clearResultTimer();
  runtime.result = undefined;
  runtime.error = undefined;
  runtime.taskStartedAt = undefined;
  if (
    runtime.taskState === 'done' ||
    runtime.taskState === 'stopped' ||
    runtime.taskState === 'error'
  ) {
    runtime.taskState = 'idle';
  }
  sendBarState();
  updateTrayMenu();
}

function clampBarToDisplays(): void {
  if (!barWindow || barWindow.isDestroyed()) {
    return;
  }
  const bounds = barWindow.getBounds();
  const area = screen.getDisplayMatching(bounds).workArea;
  const maxX = Math.max(area.x, area.x + area.width - bounds.width);
  const maxY = Math.max(area.y, area.y + area.height - bounds.height);
  const x = Math.min(Math.max(bounds.x, area.x), maxX);
  const y = Math.min(Math.max(bounds.y, area.y), maxY);
  if (x !== bounds.x || y !== bounds.y) {
    barWindow.setBounds({ ...bounds, x, y });
  }
}

function resizeBar(heightRaw: number): void {
  if (!barWindow || barWindow.isDestroyed()) {
    return;
  }
  if (typeof heightRaw !== 'number' || !Number.isFinite(heightRaw)) {
    return;
  }
  const height = Math.max(BAR_MIN_HEIGHT, Math.min(BAR_MAX_HEIGHT, Math.ceil(heightRaw)));
  const bounds = barWindow.getBounds();
  if (bounds.height === height) {
    return;
  }
  const area = screen.getDisplayMatching(bounds).workArea;
  const maxX = Math.max(area.x, area.x + area.width - bounds.width);
  const maxY = Math.max(area.y, area.y + area.height - height);
  const x = Math.min(Math.max(bounds.x, area.x), maxX);
  const y = Math.min(Math.max(bounds.y, area.y), maxY);
  barWindow.setBounds({ x, y, width: bounds.width, height });
}

function setBarClickThrough(enabled: boolean): void {
  if (!barWindow || barWindow.isDestroyed()) {
    barClickThrough = false;
    return;
  }
  if (barClickThrough === enabled) {
    return;
  }
  barClickThrough = enabled;
  try {
    barWindow.setIgnoreMouseEvents(enabled, { forward: true });
  } catch {
    try {
      barWindow.setIgnoreMouseEvents(enabled);
    } catch {
      // ignore unsupported click-through
    }
  }
}

function clearBarSuppressTimer(): void {
  if (barSuppressTimer) {
    clearTimeout(barSuppressTimer);
    barSuppressTimer = null;
  }
}

function restoreBarAfterSuppressedAction(): void {
  clearBarSuppressTimer();
  if (!barSuppressedForAction) {
    return;
  }
  barSuppressedForAction = false;
  const wasVisible = barSuppressedWasVisible;
  barSuppressedWasVisible = false;
  if (wasVisible && !consoleIsVisible() && runtime.sidecarAlive) {
    showBarInactive();
  }
}

function confirmPillCountdownMs(): number {
  const raw = process.env.ICODE_DIVE_CONFIRM_TIMEOUT_MS;
  const parsed = raw ? Number(raw) : NaN;
  if (Number.isFinite(parsed) && parsed > 0) {
    return Math.min(Math.max(Math.round(parsed), 1000), 300_000);
  }
  return CONFIRM_PILL_DEFAULT_MS;
}

function approvalAnchorFor(event: RunEvent): ConfirmPillAnchor | null {
  const windowInfo = activeWindowInfo;
  if (!windowInfo?.rect) {
    return null;
  }
  const input =
    event.input && typeof event.input === 'object'
      ? (event.input as Record<string, unknown>)
      : null;
  if (!input) {
    return null;
  }
  const num = (value: unknown): number | null =>
    typeof value === 'number' && Number.isFinite(value) ? value : null;
  const name = event.name?.trim().toLowerCase();
  if (name === 'click' || name === 'scroll') {
    const x = num(input.x);
    const y = num(input.y);
    if (x === null || y === null) {
      return null;
    }
    return normalizedPointToDip(windowInfo, x, y);
  }
  if (name === 'drag') {
    const fromX = num(input.from_x);
    const fromY = num(input.from_y);
    const toX = num(input.to_x);
    const toY = num(input.to_y);
    if (fromX === null || fromY === null || toX === null || toY === null) {
      return null;
    }
    const start = normalizedPointToDip(windowInfo, fromX, fromY);
    const end = normalizedPointToDip(windowInfo, toX, toY);
    if (!start || !end) {
      return null;
    }
    return { x: (start.x + end.x) / 2, y: (start.y + end.y) / 2 };
  }
  return null;
}

function normalizedPointToDip(
  windowInfo: DesktopWindowInfo,
  normX: number,
  normY: number,
): { x: number; y: number } | null {
  const rect = windowInfo.rect;
  if (!rect || !Number.isFinite(normX) || !Number.isFinite(normY)) {
    return null;
  }
  const rectX = rect.x ?? 0;
  const rectY = rect.y ?? 0;
  const physicalX = rectX + (normX / 1000) * rect.width;
  const physicalY = rectY + (normY / 1000) * rect.height;
  if (process.platform === 'win32') {
    try {
      const point = screen.screenToDipPoint({
        x: Math.round(physicalX),
        y: Math.round(physicalY),
      });
      return { x: point.x, y: point.y };
    } catch {
      // fall through to raw coordinates
    }
  }
  return { x: physicalX, y: physicalY };
}

function actionTouchesBar(event: RunEvent): boolean {
  if (!barWindow || barWindow.isDestroyed() || !barWindow.isVisible()) {
    return false;
  }
  const windowInfo = activeWindowInfo;
  if (!windowInfo?.rect) {
    return false;
  }
  const input =
    event.input && typeof event.input === 'object'
      ? (event.input as Record<string, unknown>)
      : null;
  if (!input) {
    return false;
  }
  const num = (value: unknown): number | null =>
    typeof value === 'number' && Number.isFinite(value) ? value : null;
  const bounds = barWindow.getBounds();
  const margin = 8;
  const barRect = {
    x: bounds.x - margin,
    y: bounds.y - margin,
    width: bounds.width + margin * 2,
    height: bounds.height + margin * 2,
  };
  const pointInBar = (point: { x: number; y: number }): boolean =>
    point.x >= barRect.x &&
    point.x <= barRect.x + barRect.width &&
    point.y >= barRect.y &&
    point.y <= barRect.y + barRect.height;
  const name = event.name?.trim().toLowerCase();
  if (name === 'click' || name === 'scroll') {
    const x = num(input.x);
    const y = num(input.y);
    if (x === null || y === null) {
      return false;
    }
    const point = normalizedPointToDip(windowInfo, x, y);
    return point ? pointInBar(point) : false;
  }
  if (name === 'drag') {
    const fromX = num(input.from_x);
    const fromY = num(input.from_y);
    const toX = num(input.to_x);
    const toY = num(input.to_y);
    if (fromX === null || fromY === null || toX === null || toY === null) {
      return false;
    }
    const start = normalizedPointToDip(windowInfo, fromX, fromY);
    const end = normalizedPointToDip(windowInfo, toX, toY);
    if (!start || !end) {
      return false;
    }
    const rect = {
      x: Math.min(start.x, end.x),
      y: Math.min(start.y, end.y),
      width: Math.abs(start.x - end.x),
      height: Math.abs(start.y - end.y),
    };
    return (
      rect.x <= barRect.x + barRect.width &&
      rect.x + rect.width >= barRect.x &&
      rect.y <= barRect.y + barRect.height &&
      rect.y + rect.height >= barRect.y
    );
  }
  return false;
}

function maybeSuppressBarForAction(event: RunEvent): void {
  if (!actionTouchesBar(event)) {
    return;
  }
  if (!barWindow || barWindow.isDestroyed() || !barWindow.isVisible()) {
    return;
  }
  barSuppressedForAction = true;
  barSuppressedWasVisible = true;
  hideBarWindow();
  clearBarSuppressTimer();
  barSuppressTimer = setTimeout(() => {
    restoreBarAfterSuppressedAction();
  }, 6000);
}


function clearOverlayMarks(immediate = false): void {
  for (const timer of overlayClearTimers.values()) {
    clearTimeout(timer);
  }
  overlayClearTimers.clear();
  toolOverlayMarks.clear();
  overlayManager?.clearAll(immediate);
}

function showOverlayForToolCall(event: RunEvent): void {
  if (!overlayManager) {
    return;
  }
  const name = event.name?.trim().toLowerCase();
  if (name !== 'click' && name !== 'scroll' && name !== 'drag') {
    return;
  }
  const windowInfo = activeWindowInfo;
  if (!windowInfo?.rect) {
    return;
  }
  const input =
    event.input && typeof event.input === 'object'
      ? (event.input as Record<string, unknown>)
      : null;
  if (!input) {
    return;
  }
  const num = (value: unknown): number | null =>
    typeof value === 'number' && Number.isFinite(value) ? value : null;
  const toolKey = event.toolCallId?.trim() || `overlay-${++overlayMarkCounter}`;
  const markId = `tool:${toolKey}`;
  const label = describeApprovalAction(name, event.input);
  const kind: 'click' | 'scroll' | 'drag' = name;
  const base = {
    id: markId,
    kind,
    label,
    tone: 'action' as const,
    ttlMs: 15000,
  };
  if (name === 'click' || name === 'scroll') {
    const x = num(input.x);
    const y = num(input.y);
    if (x === null || y === null) {
      return;
    }
    const point = normalizedPointToDip(windowInfo, x, y);
    if (!point) {
      return;
    }
    overlayManager.showMark({ ...base, screenX: point.x, screenY: point.y });
  } else {
    const fromX = num(input.from_x);
    const fromY = num(input.from_y);
    const toX = num(input.to_x);
    const toY = num(input.to_y);
    if (fromX === null || fromY === null || toX === null || toY === null) {
      return;
    }
    const start = normalizedPointToDip(windowInfo, fromX, fromY);
    const end = normalizedPointToDip(windowInfo, toX, toY);
    if (!start || !end) {
      return;
    }
    overlayManager.showMark({
      ...base,
      screenX: start.x,
      screenY: start.y,
      toScreenX: end.x,
      toScreenY: end.y,
    });
  }
  toolOverlayMarks.set(toolKey, markId);
}

function scheduleOverlayClearForTool(event: RunEvent): void {
  const key = event.toolCallId?.trim();
  if (!key) {
    return;
  }
  const markId = toolOverlayMarks.get(key);
  if (!markId) {
    return;
  }
  toolOverlayMarks.delete(key);
  const existing = overlayClearTimers.get(key);
  if (existing) {
    clearTimeout(existing);
  }
  const timer = setTimeout(() => {
    overlayClearTimers.delete(key);
    overlayManager?.clearMark(markId);
  }, 650);
  overlayClearTimers.set(key, timer);
}

function clearPreviewOverlay(): void {
  if (previewOverlayMarkId) {
    overlayManager?.clearMark(previewOverlayMarkId);
    previewOverlayMarkId = null;
  }
}

function showPreviewOverlayForToolCall(event: RunEvent): void {
  if (!overlayManager || !previewWindowInfo?.rect) {
    return;
  }
  const name = event.name?.trim().toLowerCase();
  if (name !== 'click' && name !== 'scroll' && name !== 'drag') {
    return;
  }
  const input =
    event.input && typeof event.input === 'object'
      ? (event.input as Record<string, unknown>)
      : null;
  if (!input) {
    return;
  }
  const num = (value: unknown): number | null =>
    typeof value === 'number' && Number.isFinite(value) ? value : null;
  const action = describeApprovalAction(name, event.input);
  const label = `Would ${action.charAt(0).toLowerCase()}${action.slice(1)}`;
  const markId = `preview:${event.toolCallId?.trim() || ++overlayMarkCounter}`;
  const base = {
    id: markId,
    kind: name as 'click' | 'scroll' | 'drag',
    label,
    tone: 'review' as const,
    ttlMs: 15000,
  };
  clearPreviewOverlay();
  if (name === 'click' || name === 'scroll') {
    const x = num(input.x);
    const y = num(input.y);
    if (x === null || y === null) {
      return;
    }
    const point = normalizedPointToDip(previewWindowInfo, x, y);
    if (!point) {
      return;
    }
    overlayManager.showMark({ ...base, screenX: point.x, screenY: point.y });
  } else {
    const fromX = num(input.from_x);
    const fromY = num(input.from_y);
    const toX = num(input.to_x);
    const toY = num(input.to_y);
    if (fromX === null || fromY === null || toX === null || toY === null) {
      return;
    }
    const start = normalizedPointToDip(previewWindowInfo, fromX, fromY);
    const end = normalizedPointToDip(previewWindowInfo, toX, toY);
    if (!start || !end) {
      return;
    }
    overlayManager.showMark({
      ...base,
      screenX: start.x,
      screenY: start.y,
      toScreenX: end.x,
      toScreenY: end.y,
    });
  }
  previewOverlayMarkId = markId;
}

function sendPreviewEvent(payload: PreviewEventPayload): void {
  mainWindow?.webContents.send(IPC.PREVIEW_EVENT, payload);
  onboardingWindow?.webContents.send(IPC.PREVIEW_EVENT, payload);
  if (payload.event.type === 'tool_call' && payload.event.planned) {
    showPreviewOverlayForToolCall(payload.event);
  }
}

function revealOnboardingWindow(): void {
  const window = onboardingWindow;
  if (!window || window.isDestroyed()) {
    return;
  }
  // Windows foreground-lock can ignore a plain show()/focus() after another
  // window became active during the preview; a brief topmost toggle restores
  // focus reliably.
  window.setAlwaysOnTop(true);
  window.show();
  window.moveTop();
  window.focus();
  window.setAlwaysOnTop(false);
  window.focus();
}

function restoreOnboardingAfterPreview(): void {
  if (previewSource !== 'onboarding') {
    return;
  }
  previewSource = null;
  previewWindowInfo = null;
  activeDryRunPreviewId = null;
  revealOnboardingWindow();
}

function handlePreviewEnd(payload: PreviewEndPayload): void {
  previewEpoch += 1;
  clearPreviewOverlay();
  previewWindowInfo = null;
  activeDryRunPreviewId = null;
  previewSource = null;
  mainWindow?.webContents.send(IPC.PREVIEW_END, payload);
  onboardingWindow?.webContents.send(IPC.PREVIEW_END, payload);
  if (onboardingWindow && !onboardingWindow.isDestroyed() && !onboardingWindow.isVisible()) {
    revealOnboardingWindow();
  }
}

// A destroyed window runs no renderer cleanup, so a recording started by the setup
// guide would stay open and block push-to-talk and settings saves until quit.
function cancelVoiceFromClosedOnboarding(): void {
  const sessionId = setupVoiceSessionId;
  setupVoiceSessionId = null;
  if (sessionId) {
    void client?.request('voice.cancel', { sessionId }).catch(() => undefined);
  }
}

function cancelPreviewFromClosedOnboarding(): void {
  const previewID = activeDryRunPreviewId;
  const wasOnboarding = previewSource === 'onboarding';
  previewEpoch += 1;
  clearPreviewOverlay();
  previewWindowInfo = null;
  activeDryRunPreviewId = null;
  previewSource = null;
  if (wasOnboarding && previewID && client) {
    void client.request<PreviewCancelResult>('preview.cancel', { previewId: previewID }).catch(() => undefined);
  }
}

function showOverlayForMarkEvent(event: RunEvent): void {
  if (!overlayManager || !activeWindowInfo?.rect) {
    return;
  }
  const x = typeof event.x === 'number' && Number.isFinite(event.x) ? event.x : null;
  const y = typeof event.y === 'number' && Number.isFinite(event.y) ? event.y : null;
  if (x === null || y === null) {
    return;
  }
  const point = normalizedPointToDip(activeWindowInfo, x, y);
  if (!point) {
    return;
  }
  overlayManager.showMark({
    id: `mark:${++overlayMarkCounter}`,
    kind: 'mark',
    screenX: point.x,
    screenY: point.y,
    label: event.label?.trim() || 'Mark',
    tone: 'note',
    ttlMs: 4000,
  });
}

async function queryActiveWindow(): Promise<DesktopWindowInfo | null> {
  if (!client || !runtime.sidecarAlive) {
    return null;
  }
  try {
    return await client.request<DesktopWindowInfo>('window.active');
  } catch {
    return null;
  }
}

async function captureActiveWindow(): Promise<void> {
  if (!barWindow || barWindow.isDestroyed() || consoleIsVisible()) {
    return;
  }
  if (barWindow.isFocused() || confirmPillManager?.isFocused()) {
    return;
  }
  const window = await queryActiveWindow();
  if (!window || !window.id || window.id.trim() === '') {
    return;
  }
  if (
    barWindow &&
    !barWindow.isDestroyed() &&
    !barWindow.isFocused() &&
    !consoleIsVisible() &&
    !confirmPillManager?.isFocused()
  ) {
    previousWindowId = window.id;
    activeWindowInfo = window;
  }
}

function startActiveWindowPolling(): void {
  if (activeWindowPollTimer) {
    return;
  }
  activeWindowPollTimer = setInterval(() => {
    if (!barWindow || barWindow.isDestroyed() || barWindow.isFocused()) {
      return;
    }
    if (confirmPillManager?.isFocused()) {
      return;
    }
    if (consoleIsVisible() || activeWindowPollInFlight) {
      return;
    }
    if (!barWindow.isVisible() && !isTaskActive()) {
      return;
    }
    activeWindowPollInFlight = true;
    void queryActiveWindow()
      .then((window) => {
        if (!window || !window.id || window.id.trim() === '') {
          return;
        }
        if (
          barWindow &&
          !barWindow.isDestroyed() &&
          !barWindow.isFocused() &&
          !consoleIsVisible() &&
          !confirmPillManager?.isFocused() &&
          (barWindow.isVisible() || isTaskActive())
        ) {
          previousWindowId = window.id;
          activeWindowInfo = window;
        }
      })
      .finally(() => {
        activeWindowPollInFlight = false;
      });
  }, 180);
}

function stopActiveWindowPolling(): void {
  if (activeWindowPollTimer) {
    clearInterval(activeWindowPollTimer);
    activeWindowPollTimer = null;
  }
}

function showBarFocus(): void {
  if (consoleIsVisible()) {
    return;
  }
  const reveal = () => {
    if (!barWindow || barWindow.isDestroyed() || consoleIsVisible()) {
      return;
    }
    if (barWindow.isMinimized()) {
      barWindow.restore();
    }
    barWindow.show();
    barWindow.focus();
    barWindow.webContents.send(IPC.BAR_FOCUS_INPUT);
  };
  if (!barWindow || barWindow.isDestroyed()) {
    void createBarWindow().then(reveal);
    return;
  }
  if (barWindow.isFocused()) {
    reveal();
    return;
  }
  // Remember the window the user came from before we take foreground.
  void Promise.race([captureActiveWindow(), sleep(160)]).finally(reveal);
}

function showBarInactive(): void {
  if (barSuppressedForAction) {
    return;
  }
  if (!barWindow || barWindow.isDestroyed()) {
    return;
  }
  if (!barWindow.isVisible()) {
    barWindow.showInactive();
  }
}

function hideBarWindow(): void {
  if (!barWindow || barWindow.isDestroyed()) {
    return;
  }
  if (barWindow.isVisible()) {
    barWindow.hide();
  }
}

async function releaseBarFocus(): Promise<void> {
  if (!barWindow || barWindow.isDestroyed()) {
    return;
  }
  if (!barWindow.isFocused()) {
    return;
  }
  const target = previousWindowId;
  if (!target) {
    barWindow.blur();
    return;
  }
  try {
    await requireClient().request('window.focus', { windowId: target });
  } catch {
    if (barWindow && !barWindow.isDestroyed()) {
      barWindow.blur();
    }
  }
}

async function createBarWindow(): Promise<void> {
  if (barWindow && !barWindow.isDestroyed()) {
    return;
  }
  const area = screen.getPrimaryDisplay().workArea;
  const bar = new BrowserWindow({
    x: Math.round(area.x + (area.width - BAR_WIDTH) / 2),
    y: area.y + 12,
    width: BAR_WIDTH,
    height: BAR_INITIAL_HEIGHT,
    frame: false,
    transparent: true,
    resizable: false,
    movable: true,
    skipTaskbar: true,
    alwaysOnTop: true,
    show: false,
    hasShadow: false,
    backgroundColor: '#00000000',
    webPreferences: {
      preload: path.join(__dirname, '../preload/bar-preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
    },
  });
  barWindow = bar;
  if (contentProtectionEnabled()) {
    try {
      bar.setContentProtection(true);
    } catch {
      // Content protection is best-effort across platforms.
    }
  }
  try {
    bar.setAlwaysOnTop(true, 'screen-saver');
  } catch {
    bar.setAlwaysOnTop(true);
  }
  bar.on('closed', () => {
    if (barWindow === bar) {
      barWindow = null;
    }
  });
  bar.on('blur', () => {
    setTimeout(() => {
      void captureActiveWindow();
    }, 80);
  });
  bar.webContents.on('did-finish-load', () => {
    sendBarState();
  });
  await bar.loadFile(path.join(__dirname, '../renderer/bar.html'));
}

function sendConsoleNavigate(section: ConsoleSection): void {
  if (!mainWindow || mainWindow.isDestroyed()) {
    return;
  }
  mainWindow.webContents.send(IPC.CONSOLE_NAVIGATE, section);
}

function showMainWindow(section?: ConsoleSection): void {
  const reveal = () => {
    if (!mainWindow || mainWindow.isDestroyed()) {
      return;
    }
    confirmPillManager?.hide();
    overlayManager?.suppress();
    hideBarWindow();
    if (mainWindow.isMinimized()) {
      mainWindow.restore();
    }
    mainWindow.show();
    mainWindow.focus();
    if (section) {
      sendConsoleNavigate(section);
    }
  };
  if (!mainWindow || mainWindow.isDestroyed()) {
    void createWindow().then(reveal);
    return;
  }
  reveal();
}

async function refreshSidecarConfig(): Promise<void> {
  if (!client || configRefreshPending) {
    return;
  }
  configRefreshPending = true;
  try {
    sidecarConfig = await client.request<ConfigView>('config.get');
    sendBarState();
  } catch {
    // Sidecar may still be starting; the next ping/status refreshes it.
  } finally {
    configRefreshPending = false;
  }
}

function setVoiceAwake(active: boolean): void {
  if (active) {
    if (powerBlockerId === null) {
      powerBlockerId = powerSaveBlocker.start('prevent-app-suspension');
    }
    return;
  }
  if (powerBlockerId !== null) {
    if (powerSaveBlocker.isStarted(powerBlockerId)) {
      powerSaveBlocker.stop(powerBlockerId);
    }
    powerBlockerId = null;
  }
}

function sendStatus(status: SidecarStatus): void {
  lastStatus = status;
  runtime.sidecarAlive = status.alive;
  runtime.sidecarMessage = status.message;
  if (!status.alive) {
    setVoiceAwake(false);
    sidecarConfig = null;
    clearOverlayMarks(true);
    confirmPillManager?.hide();
    confirmRequests.clear();
    if (previewSource === 'onboarding' || activeDryRunPreviewId) {
      handlePreviewEnd({
        previewId: activeDryRunPreviewId ?? '',
        dryRun: true,
        plannedCount: 0,
        error: status.message || 'Runtime went offline during the dry run.',
        finishReason: 'error',
      });
    }
  }
  mainWindow?.webContents.send(IPC.STATUS, status);
  updateTrayMenu();
  sendBarState();
  if (status.alive) {
    void refreshSidecarConfig();
  }
}

function sendEvent(event: RunEvent): void {
  mainWindow?.webContents.send(IPC.EVENT, event);
  switch (event.type) {
    case 'state':
      if (event.state) {
        runtime.taskState = event.state;
        if (event.state === 'planning') {
          runtime.error = undefined;
          runtime.currentStep = 'Planning next step…';
          if (runtime.result) {
            clearResultTimer();
            runtime.result = undefined;
          }
          if (runtime.taskStartedAt === undefined) {
            runtime.taskStartedAt = Date.now();
          }
        }
      }
      sendBarState();
      updateTrayMenu();
      break;
    case 'tool_call':
      runtime.currentStep = describeToolCall(
        event.name ?? '',
        event.input,
        'active',
      );
      maybeSuppressBarForAction(event);
      showOverlayForToolCall(event);
      sendBarState();
      break;
    case 'tool_result':
      runtime.currentStep = undefined;
      restoreBarAfterSuppressedAction();
      scheduleOverlayClearForTool(event);
      sendBarState();
      break;
    case 'mark':
      showOverlayForMarkEvent(event);
      break;
    case 'approval_request': {
      runtime.approvalPending += 1;
      runtime.approvalName = event.name;
      runtime.currentStep = 'Waiting for your approval…';
      const approval: BarApproval = {
        requestId: event.requestId?.trim() || `approval-${Date.now()}`,
        toolCallId: event.toolCallId,
        name: event.name || 'action',
        action: describeApprovalAction(event.name ?? '', event.input),
        input: event.input,
        reason: event.reason,
        requestedAt: Date.now(),
      };
      runtime.approval = approval;
      // An approval pauses before execution; bring the Bar back even if the
      // upcoming action had temporarily suppressed it.
      restoreBarAfterSuppressedAction();
      sendBarState();
      if (!consoleIsVisible()) {
        showBarInactive();
        const anchor = approvalAnchorFor(event);
        if (anchor && confirmPillManager) {
          confirmPillManager.show({
            approval: {
              requestId: approval.requestId,
              action: approval.action,
              reason: approval.reason,
              countdownMs: confirmPillCountdownMs(),
            },
            anchor,
          });
        } else {
          confirmPillManager?.hide();
        }
      } else {
        confirmPillManager?.hide();
      }
      break;
    }
    case 'approval_resolved': {
      const resolvedId = event.requestId?.trim();
      if (resolvedId) {
        confirmPillManager?.hideForRequest(resolvedId);
        confirmRequests.delete(resolvedId);
      }
      runtime.approvalPending = Math.max(0, runtime.approvalPending - 1);
      if (resolvedId && runtime.approval?.requestId === resolvedId) {
        runtime.approval = undefined;
      }
      if (runtime.approvalPending === 0) {
        runtime.approvalName = undefined;
        runtime.approval = undefined;
        confirmPillManager?.hide();
        confirmRequests.clear();
        mainWindow?.flashFrame(false);
      }
      sendBarState();
      break;
    }
    case 'run_end': {
      const reason = event.finishReason;
      const kind = reason === 'done' ? 'done' : reason === 'stopped' ? 'stopped' : 'error';
      const durationMs =
        runtime.taskStartedAt !== undefined
          ? Math.max(0, Date.now() - runtime.taskStartedAt)
          : undefined;
      const message =
        kind === 'error' ? event.error || `Task finished: ${reason || 'error'}` : undefined;
      clearResultTimer();
      restoreBarAfterSuppressedAction();
      clearOverlayMarks();
      confirmPillManager?.hide();
      confirmRequests.clear();
      runtime.taskState = kind;
      runtime.result = { kind, message, durationMs };
      runtime.error = kind === 'error' ? message : undefined;
      runtime.approvalPending = 0;
      runtime.approvalName = undefined;
      runtime.approval = undefined;
      runtime.currentStep = undefined;
      if (kind !== 'error') {
        scheduleResultClear();
      }
      mainWindow?.flashFrame(false);
      sendBarState();
      updateTrayMenu();
      break;
    }
    default:
      break;
  }
}

function sendLiveEvent(event: LiveEvent): void {
  barWindow?.webContents.send(IPC.LIVE_EVENT, event);
  mainWindow?.webContents.send(IPC.LIVE_EVENT, event);
  onboardingWindow?.webContents.send(IPC.LIVE_EVENT, event);
}

function sendVoiceEvent(event: VoiceEvent): void {
  barWindow?.webContents.send(IPC.VOICE_EVENT, event);
  mainWindow?.webContents.send(IPC.VOICE_EVENT, event);
  onboardingWindow?.webContents.send(IPC.VOICE_EVENT, event);
  if (event.type === 'voice_state') {
    if (event.state === 'listening') {
      setVoiceAwake(true);
      runtime.voiceError = undefined;
      runtime.error = undefined;
    } else if (event.state === 'idle') {
      setVoiceAwake(false);
    }
    if (event.state) {
      runtime.voiceState = event.state;
    }
    sendBarState();
    return;
  }
  if (event.type === 'voice_transcript' && event.text) {
    runtime.transcript = event.text.trim();
    runtime.voiceError = undefined;
    sendBarState();
    return;
  }
  if (event.type === 'voice_error') {
    runtime.voiceError = event.message || 'Voice capture failed';
    runtime.voiceState = 'idle';
    setVoiceAwake(false);
    sendBarState();
  }
}

function sendPttEvent(event: PttEvent): void {
  if (event.action === 'stop') {
    setVoiceAwake(false);
  }
  if (onboardingWindow && !onboardingWindow.isDestroyed()) {
    onboardingWindow.webContents.send(IPC.PTT_EVENT, event);
    return;
  }
  if (consoleIsVisible()) {
    return;
  }
  if (event.action === 'pressed' && barWindow && !barWindow.isDestroyed() && !barWindow.isVisible()) {
    barWindow.showInactive();
  }
  barWindow?.webContents.send(IPC.PTT_EVENT, event);
}

function isAudioCaptureWindow(webContents: Electron.WebContents | null): boolean {
  if (!webContents) {
    return false;
  }
  if (barWindow && !barWindow.isDestroyed() && webContents === barWindow.webContents) {
    return true;
  }
  return Boolean(
    onboardingWindow &&
      !onboardingWindow.isDestroyed() &&
      webContents === onboardingWindow.webContents,
  );
}

function configureMediaPermissions(): void {
  const mediaSession = session.defaultSession;
  mediaSession.setPermissionRequestHandler((webContents, permission, callback, details) => {
    if (permission !== 'media' || !isAudioCaptureWindow(webContents)) {
      callback(false);
      return;
    }
    const mediaTypes = (details as { mediaTypes?: string[] }).mediaTypes ?? [];
    callback(mediaTypes.every((type) => type === 'audio'));
  });
  mediaSession.setPermissionCheckHandler((webContents, permission) => {
    return permission === 'media' && isAudioCaptureWindow(webContents);
  });
}

function isInsideDir(targetPath: string, baseDir: string): boolean {
  const target = path.resolve(targetPath);
  const base = path.resolve(baseDir);
  const normalize = (value: string) => (process.platform === 'win32' ? value.toLowerCase() : value);
  const normalizedTarget = normalize(target);
  const normalizedBase = normalize(base);
  return normalizedTarget === normalizedBase || normalizedTarget.startsWith(normalizedBase + path.sep);
}

function windowForSender(sender: Electron.WebContents): BrowserWindow | null {
  if (mainWindow && !mainWindow.isDestroyed() && mainWindow.webContents === sender) {
    return mainWindow;
  }
  if (onboardingWindow && !onboardingWindow.isDestroyed() && onboardingWindow.webContents === sender) {
    return onboardingWindow;
  }
  return null;
}

function requireClient(): SidecarClient {
  if (!client) {
    throw new Error('sidecar is not available');
  }
  return client;
}

function requireSecrets(): SecretStore {
  if (!secretStore) {
    throw new Error('secure storage is not initialized');
  }
  return secretStore;
}

function settingsSnapshot(): SettingsSnapshot {
  return {
    ...buildSettingsSnapshot(
      currentSettings,
      resolveWhisperPaths(pathOptions()),
      secretStore?.hasApiKey() ?? false,
      secretStore?.hasLiveApiKey() ?? false,
    ),
    dataDir,
  };
}

function registerIpc(): void {
  ipcMain.on(IPC.WINDOW_MINIMIZE, (event) => {
    const window = windowForSender(event.sender);
    if (window && window.isMinimizable()) {
      window.minimize();
    }
  });
  ipcMain.on(IPC.WINDOW_TOGGLE_MAXIMIZE, (event) => {
    const window = windowForSender(event.sender);
    if (!window || !window.isMaximizable()) {
      return;
    }
    if (window.isMaximized()) {
      window.unmaximize();
    } else {
      window.maximize();
    }
  });
  ipcMain.on(IPC.WINDOW_CLOSE, (event) => {
    const window = windowForSender(event.sender);
    if (window) {
      window.close();
    }
  });
  ipcMain.handle(IPC.WINDOW_IS_MAXIMIZED, (event) => {
    const window = windowForSender(event.sender);
    return window ? window.isMaximized() : false;
  });
  ipcMain.handle(IPC.PING, async () => {
    const result = await requireClient().request<PingResult>('ping');
    void refreshSidecarConfig();
    return result;
  });
  ipcMain.handle(IPC.CONFIG_GET, () => requireClient().request<ConfigView>('config.get'));
  ipcMain.handle(IPC.MODEL_CHECK, () => requireClient().request<ModelCheckResult>('model.check'));
  ipcMain.handle(IPC.SETTINGS_GET, () => settingsSnapshot());
  ipcMain.handle(IPC.SETTINGS_SAVE, async (event, raw: unknown, rawSecret?: unknown) => {
    const next = validateRawSettings(raw);
    if (isTaskActive() || runtime.voiceState !== 'idle') {
      throw new Error('Cannot change settings while a task or voice session is active');
    }
    let secretUpdate: SaveSecretUpdate | undefined;
    if (rawSecret && typeof rawSecret === 'object') {
      const record = rawSecret as Record<string, unknown>;
      const next: SaveSecretUpdate = {};
      for (const key of ['apiKey', 'liveApiKey'] as const) {
        if (!(key in record)) {
          continue;
        }
        const value = record[key];
        if (value === null) {
          next[key] = null;
        } else if (typeof value === 'string' && value.trim()) {
          next[key] = value.trim();
        }
      }
      if (Object.keys(next).length > 0) {
        secretUpdate = next;
      }
    }
    const sender = event.sender;
    const sendProgress = (stage: SettingsSaveProgress['stage'], message?: string) => {
      if (!sender.isDestroyed()) {
        sender.send(IPC.SETTINGS_SAVE_PROGRESS, { stage, message } satisfies SettingsSaveProgress);
      }
    };
    sendProgress('saving');
    try {
      if (secretUpdate?.apiKey === null) {
        requireSecrets().clearApiKey();
      } else if (typeof secretUpdate?.apiKey === 'string') {
        requireSecrets().setApiKey(secretUpdate.apiKey);
      }
      if (secretUpdate?.liveApiKey === null) {
        requireSecrets().clearLiveApiKey();
      } else if (typeof secretUpdate?.liveApiKey === 'string') {
        requireSecrets().setLiveApiKey(secretUpdate.liveApiKey);
      }
      saveSettingsFile(settingsFile, next);
      sendProgress('restarting');
      await restartSidecar(next);
      applyContentProtection(contentProtectionEnabled());
      const snapshot = settingsSnapshot();
      sendProgress('ready');
      return snapshot;
    } catch (error) {
      sendProgress('error', error instanceof Error ? error.message : String(error));
      throw error;
    }
  });
  ipcMain.handle(IPC.RUNS_LIST, (_event, limit?: number) =>
    requireClient().request<RunListResult>('runs.list', typeof limit === 'number' ? { limit } : {}),
  );
  ipcMain.handle(IPC.RUNS_GET, (_event, runId: string) =>
    requireClient().request<RunGetResult>('runs.get', { runId }),
  );
  ipcMain.handle(IPC.RUNS_CLEAR, () => requireClient().request<RunsClearResult>('runs.clear'));
  ipcMain.handle(IPC.RUNS_REVEAL, (_event, runId: unknown) => {
    if (typeof runId !== 'string' || !/^[A-Za-z0-9._-]+$/.test(runId)) {
      throw new Error('invalid runId');
    }
    const runFile = path.join(dataDir, 'runs', runId, 'run.json');
    if (!isInsideDir(runFile, dataDir) || !fs.existsSync(runFile)) {
      throw new Error('Run folder not found');
    }
    shell.showItemInFolder(runFile);
    return { ok: true };
  });
  ipcMain.handle(IPC.OPEN_DATA_FOLDER, async () => {
    fs.mkdirSync(dataDir, { recursive: true });
    const problem = await shell.openPath(dataDir);
    if (problem) {
      throw new Error(problem);
    }
    return { ok: true };
  });
  ipcMain.handle(IPC.OPEN_EXTERNAL, async (_event, raw: unknown) => {
    if (typeof raw !== 'string') {
      throw new Error('invalid url');
    }
    let target: URL;
    try {
      target = new URL(raw);
    } catch {
      throw new Error('invalid url');
    }
    if (target.protocol !== 'https:' || !EXTERNAL_LINK_HOSTS.has(target.hostname.toLowerCase())) {
      throw new Error('url is not allowed');
    }
    await shell.openExternal(target.toString());
    return { ok: true };
  });
  ipcMain.handle(IPC.COPY_TEXT, (_event, text: unknown) => {
    if (typeof text !== 'string' || text.length > 2_000_000) {
      throw new Error('invalid text');
    }
    clipboard.writeText(text);
    return { ok: true };
  });
  ipcMain.handle(IPC.TASK_SUBMIT, async (event, text: string) => {
    const fromBar = Boolean(
      barWindow && !barWindow.isDestroyed() && event.sender === barWindow.webContents,
    );
    if (fromBar) {
      // Give foreground back to the target app before the harness starts observing.
      await releaseBarFocus();
    }
    const result = await requireClient().request<SubmitResult>('task.submit', { text });
    if (result.accepted) {
      clearResultTimer();
      clearOverlayMarks();
      confirmPillManager?.hide();
      confirmRequests.clear();
      runtime.result = undefined;
      runtime.error = undefined;
      runtime.currentStep = 'Planning next step…';
      runtime.approvalPending = 0;
      runtime.approvalName = undefined;
      runtime.approval = undefined;
      if (!isTaskActive()) {
        runtime.taskState = 'planning';
      }
      if (runtime.taskStartedAt === undefined) {
        runtime.taskStartedAt = Date.now();
      }
      mainWindow?.webContents.send(IPC.CONSOLE_TASK, {
        taskId: result.taskId,
        text: text.trim(),
      });
      sendBarState();
      updateTrayMenu();
    }
    return result;
  });
  ipcMain.handle(IPC.STOP, () => requireClient().request<StopResult>('stop', {}));
  ipcMain.handle(IPC.CONFIRM, async (_event, requestId: string, allow: boolean) => {
    const id = typeof requestId === 'string' ? requestId.trim() : '';
    if (!id) {
      throw new Error('requestId is required');
    }
    const existing = confirmRequests.get(id);
    if (existing) {
      return existing;
    }
    const pending = (async (): Promise<ConfirmResult> => {
      // A real click on Console, Bar, or the Confirm Pill makes it foreground;
      // hand the target window back before the harness resumes so its
      // active-window check still passes.
      const target = previousWindowId;
      if (target) {
        try {
          await requireClient().request('window.focus', { windowId: target });
        } catch {
          // Best-effort; the sidecar will surface an active-window error if needed.
        }
      }
      confirmPillManager?.hideForRequest(id);
      if (mainWindow && !mainWindow.isDestroyed() && mainWindow.isVisible()) {
        mainWindow.flashFrame(false);
        mainWindow.hide();
        showBarInactive();
      } else if (!consoleIsVisible()) {
        showBarInactive();
      }
      return requireClient().request<ConfirmResult>('confirm.response', {
        requestId: id,
        allow: allow === true,
      });
    })();
    confirmRequests.set(id, pending);
    try {
      const result = await pending;
      if (!result.ok && confirmRequests.get(id) === pending) {
        confirmRequests.delete(id);
      }
      return result;
    } catch (error) {
      if (confirmRequests.get(id) === pending) {
        confirmRequests.delete(id);
      }
      throw error;
    }
  });
  ipcMain.handle(IPC.STATUS_GET, () => lastStatus);
  ipcMain.handle(IPC.BAR_STATE_GET, () => buildBarState());
  ipcMain.on(IPC.BAR_RESIZE, (_event, height: number) => resizeBar(height));
  ipcMain.on(IPC.PILL_RESIZE, (_event, height: number) => {
    if (typeof height === 'number') {
      confirmPillManager?.setHeight(height);
    }
  });
  ipcMain.on(IPC.BAR_HIDE, () => hideBarWindow());
  ipcMain.on(IPC.BAR_FOCUS, () => showBarFocus());
  ipcMain.on(IPC.ONBOARDING_OPEN, () => {
    void openOnboardingFromSettings();
  });
  // The setup guide saves settings on several steps, and on a re-run those saves
  // already carry onboardingComplete, so only its Finish button may close it.
  ipcMain.on(IPC.ONBOARDING_FINISH, (event) => {
    if (onboardingWindow && !onboardingWindow.isDestroyed() && event.sender === onboardingWindow.webContents) {
      finishOnboarding();
    }
  });
  ipcMain.handle(IPC.PREVIEW_START, async (event, text: unknown) => {
    if (typeof text !== 'string' || !text.trim()) {
      throw new Error('text is required');
    }
    if (previewSource === 'onboarding' || activeDryRunPreviewId) {
      throw new Error('A dry run is already running');
    }
    const activeClient = requireClient();
    const fromOnboarding = Boolean(
      onboardingWindow &&
        !onboardingWindow.isDestroyed() &&
        event.sender === onboardingWindow.webContents,
    );
    const epoch = previewEpoch;
    if (fromOnboarding) {
      previewSource = 'onboarding';
      onboardingWindow?.hide();
      await sleep(300);
      const deadline = Date.now() + 1500;
      let candidate: DesktopWindowInfo | null = null;
      while (Date.now() < deadline) {
        const window = await queryActiveWindow();
        if (
          window &&
          window.id &&
          window.id.trim() !== '' &&
          window.title !== 'iCode Dive Setup' &&
          window.title !== 'iCode Dive'
        ) {
          candidate = window;
          break;
        }
        await sleep(120);
      }
      previewWindowInfo = candidate;
      clearPreviewOverlay();
    }
    try {
      const result = await activeClient.request<PreviewStartResult>('preview.start', {
        text: text.trim(),
      });
      if (epoch === previewEpoch) {
        activeDryRunPreviewId = result.previewId;
      }
      return result;
    } catch (error) {
      if (fromOnboarding && previewSource === 'onboarding') {
        restoreOnboardingAfterPreview();
      }
      throw error;
    }
  });
  ipcMain.handle(IPC.PREVIEW_CANCEL, async (_event, previewId: unknown) => {
    if (typeof previewId !== 'string' || !previewId.trim()) {
      throw new Error('previewId is required');
    }
    const result = await requireClient().request<PreviewCancelResult>('preview.cancel', {
      previewId: previewId.trim(),
    });
    return result;
  });
  ipcMain.on(IPC.BAR_OPEN_CONSOLE, (_event, section: ConsoleSection) => {
    if (section === 'task' || section === 'history' || section === 'settings') {
      showMainWindow(section);
    }
  });
  ipcMain.on(IPC.BAR_DISMISS_RESULT, () => dismissResult());
  ipcMain.on(IPC.BAR_SET_CLICK_THROUGH, (event, enabled: boolean) => {
    if (barWindow && !barWindow.isDestroyed() && event.sender === barWindow.webContents) {
      setBarClickThrough(enabled === true);
    }
  });
  ipcMain.handle(IPC.VOICE_START, async (event, sampleRate: number, channels: number, format: 'pcm16') => {
    const fromSetup = event.sender === onboardingWindow?.webContents;
    const result = await requireClient().request<VoiceStartResult>('voice.start', { sampleRate, channels, format });
    if (fromSetup) {
      setupVoiceSessionId = result.sessionId;
      // The window may have closed while the session was starting.
      if (!onboardingWindow) {
        cancelVoiceFromClosedOnboarding();
      }
    }
    return result;
  });
  ipcMain.handle(IPC.VOICE_PCM, (_event, sessionId: string, seq: number, pcmBase64: string) => {
    if (typeof sessionId !== 'string' || !sessionId || typeof pcmBase64 !== 'string') {
      throw new Error('invalid voice.pcm parameters');
    }
    if (pcmBase64.length > 2_000_000) {
      throw new Error('voice frame is too large');
    }
    requireClient().notify('voice.pcm', { sessionId, seq, pcm: pcmBase64 });
    return { ok: true };
  });
  ipcMain.handle(IPC.VOICE_STOP, (_event, sessionId: string) =>
    requireClient().request<VoiceStopResult>('voice.stop', { sessionId }),
  );
  ipcMain.handle(IPC.VOICE_CANCEL, (_event, sessionId: string) =>
    requireClient().request<VoiceCancelResult>('voice.cancel', {
      sessionId: typeof sessionId === 'string' ? sessionId : '',
    }),
  );
  ipcMain.handle(IPC.LIVE_PROVIDERS_LIST, () =>
    requireClient().request<LiveProvidersResult>('live.providers.list'),
  );
  ipcMain.handle(IPC.LIVE_START, (_event, params: LiveStartParams) => {
    if (!params || typeof params !== 'object' || typeof params.provider !== 'string' || !params.provider.trim()) {
      throw new Error('live.start requires a provider');
    }
    return requireClient().request<LiveStartResult>('live.start', {
      provider: params.provider.trim(),
      model: typeof params.model === 'string' ? params.model.trim() : undefined,
      region: typeof params.region === 'string' ? params.region.trim() : undefined,
      workspaceId: typeof params.workspaceId === 'string' ? params.workspaceId.trim() : undefined,
      instructions: typeof params.instructions === 'string' ? params.instructions : undefined,
      vadMode: typeof params.vadMode === 'string' ? params.vadMode : undefined,
      outputAudio: params.outputAudio === true,
      video: params.video,
    });
  });
  ipcMain.handle(
    IPC.LIVE_AUDIO,
    (
      _event,
      sessionId: string,
      seq: number,
      pcmBase64: string,
      sampleRate?: number,
      timestampMs?: number,
    ) => {
      if (typeof sessionId !== 'string' || !sessionId || typeof pcmBase64 !== 'string') {
        throw new Error('invalid live.audio parameters');
      }
      if (pcmBase64.length > 2_000_000) {
        throw new Error('live audio frame is too large');
      }
      requireClient().notify('live.audio', {
        sessionId,
        seq: Number.isFinite(seq) ? Math.trunc(seq) : 0,
        pcm: pcmBase64,
        sampleRate: Number.isFinite(sampleRate) ? Math.trunc(sampleRate as number) : 16000,
        timestampMs: Number.isFinite(timestampMs) ? Math.trunc(timestampMs as number) : Date.now(),
      });
      return { ok: true };
    },
  );
  ipcMain.handle(IPC.LIVE_TEXT, (_event, sessionId: string, text: string) => {
    if (typeof sessionId !== 'string' || !sessionId || typeof text !== 'string' || !text.trim()) {
      throw new Error('live.text requires sessionId and text');
    }
    return requireClient().request<{ ok: boolean }>('live.text', {
      sessionId,
      text: text.trim(),
    });
  });
  ipcMain.handle(IPC.LIVE_INTERRUPT, (_event, sessionId: string) => {
    if (typeof sessionId !== 'string' || !sessionId) {
      throw new Error('live.interrupt requires sessionId');
    }
    return requireClient().request<{ ok: boolean }>('live.interrupt', { sessionId });
  });
  ipcMain.handle(IPC.LIVE_STOP, (_event, sessionId: string) =>
    requireClient().request<LiveStopResult>('live.stop', {
      sessionId: typeof sessionId === 'string' ? sessionId : '',
    }),
  );
  ipcMain.handle(IPC.FRAME_DATA_URL, async (_event, framePath: string) => {
    if (!framePath || !dataDir || !isInsideDir(framePath, dataDir)) {
      return null;
    }
    try {
      const data = fs.readFileSync(framePath);
      const mimeType = framePath.toLowerCase().endsWith('.png') ? 'image/png' : 'image/jpeg';
      return `data:${mimeType};base64,${data.toString('base64')}`;
    } catch {
      return null;
    }
  });
}

async function createWindow(): Promise<void> {
  if (mainWindow && !mainWindow.isDestroyed()) {
    return;
  }
  const iconPath = resolveIconPath();
  const window = new BrowserWindow({
    width: 1080,
    height: 800,
    minWidth: 840,
    minHeight: 600,
    show: false,
    roundedCorners: true,
    backgroundColor: '#0b1220',
    autoHideMenuBar: true,
    title: 'iCode Dive',
    ...(process.platform === 'darwin'
      ? { titleBarStyle: 'hiddenInset' as const, trafficLightPosition: { x: 14, y: 14 } }
      : { frame: false }),
    ...(iconPath ? { icon: iconPath } : {}),
    webPreferences: {
      preload: path.join(__dirname, '../preload/preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
    },
  });
  mainWindow = window;
  if (process.platform !== 'darwin') {
    window.setAutoHideMenuBar(true);
    window.setMenuBarVisibility(false);
  }
  window.on('maximize', () => {
    if (!window.isDestroyed()) {
      window.webContents.send(IPC.WINDOW_MAXIMIZED, true);
    }
  });
  window.on('unmaximize', () => {
    if (!window.isDestroyed()) {
      window.webContents.send(IPC.WINDOW_MAXIMIZED, false);
    }
  });
  if (contentProtectionEnabled()) {
    try {
      window.setContentProtection(true);
    } catch {
      // Content protection is best-effort across platforms.
    }
  }
  window.on('show', () => {
    if (!quitting) {
      hideBarWindow();
    }
  });
  window.on('hide', () => {
    if (!quitting) {
      overlayManager?.resume();
      showBarInactive();
    }
  });
  window.on('close', (event) => {
    if (!quitting) {
      event.preventDefault();
      window.hide();
      showBarInactive();
      if (process.platform === 'win32' && tray && !trayHintShown) {
        trayHintShown = true;
        try {
          tray.displayBalloon({
            iconType: 'info',
            title: 'iCode Dive',
            content: 'Still running in the system tray. Use Quit in the tray menu to exit.',
          });
        } catch {
          // ignore balloon failures
        }
      }
    }
  });
  window.on('closed', () => {
    if (mainWindow === window) {
      mainWindow = null;
    }
  });

  Menu.setApplicationMenu(null);
  if (process.env.VITE_DEV_SERVER_URL) {
    await window.loadURL(process.env.VITE_DEV_SERVER_URL);
  } else {
    await window.loadFile(path.join(__dirname, '../renderer/index.html'));
  }
}

function updateTrayMenu(): void {
  if (!tray) {
    return;
  }
  tray.setContextMenu(
    Menu.buildFromTemplate([
      {
        label: 'Show Dive Bar',
        click: () => showBarFocus(),
      },
      {
        label: 'Open Console',
        click: () => showMainWindow('task'),
      },
      {
        label: 'Stop current task',
        enabled: isTaskActive(),
        click: () => {
          void requireClient()
            .request('stop', {})
            .catch((error) => {
              runtime.error = error instanceof Error ? error.message : String(error);
              sendBarState();
            });
        },
      },
      { type: 'separator' },
      {
        label: 'Quit',
        click: () => {
          void shutdownAndQuit();
        },
      },
    ]),
  );
}

function createTray(): void {
  if (tray) {
    return;
  }
  const iconPath = resolveIconPath();
  if (!iconPath) {
    return;
  }
  try {
    const image = nativeImage.createFromPath(iconPath);
    const trayIcon = image.isEmpty() ? iconPath : image.resize({ width: 16, height: 16 });
    tray = new Tray(trayIcon);
    tray.setToolTip('iCode Dive');
    tray.on('click', () => {
      if (consoleIsVisible()) {
        mainWindow?.focus();
        return;
      }
      if (barWindow && !barWindow.isDestroyed() && barWindow.isVisible() && barWindow.isFocused()) {
        hideBarWindow();
      } else {
        showBarFocus();
      }
    });
    tray.on('double-click', () => showMainWindow('task'));
    updateTrayMenu();
  } catch {
    tray = null;
  }
}

function createClient(args: string[], env: NodeJS.ProcessEnv): void {
  const binaryPath = resolveSidecarBinary(pathOptions());
  const newClient = new SidecarClient(
    binaryPath,
    args,
    path.join(app.getPath('userData'), 'logs', 'sidecar.log'),
    env,
  );
  newClient.on('event', sendEvent);
  newClient.on('status', sendStatus);
  newClient.on('voice', sendVoiceEvent);
  newClient.on('live', sendLiveEvent);
  newClient.on('ptt', sendPttEvent);
  newClient.on('previewEvent', sendPreviewEvent);
  newClient.on('previewEnd', handlePreviewEnd);
  client = newClient;
  newClient.start();
}

function startSidecar(): void {
  const whisperPaths = resolveWhisperPaths(pathOptions());
  const args = buildSidecarArgs({
    settings: currentSettings,
    env: process.env,
    dataDir,
    whisperPaths,
    platform: process.platform,
  });
  const childEnv: NodeJS.ProcessEnv = { ...process.env };
  const apiKey = secretStore?.getApiKey() ?? null;
  if (apiKey) {
    childEnv.ICODE_DIVE_API_KEY = apiKey;
  } else {
    delete childEnv.ICODE_DIVE_API_KEY;
  }
  const liveApiKey = secretStore?.getLiveApiKey() ?? null;
  if (liveApiKey) {
    childEnv.ICODE_DIVE_LIVE_API_KEY = liveApiKey;
  } else {
    delete childEnv.ICODE_DIVE_LIVE_API_KEY;
  }
  createClient(args, childEnv);
}

async function stopSidecar(): Promise<void> {
  const active = client;
  client = null;
  if (!active) {
    return;
  }
  active.removeAllListeners();
  await active.shutdown(2000);
  runtime.sidecarAlive = false;
  sidecarConfig = null;
  sendBarState();
  updateTrayMenu();
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function waitForSidecarPing(timeoutMs = 4000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let lastError: unknown = null;
  while (Date.now() < deadline) {
    if (!client) {
      throw new Error('sidecar is not running');
    }
    try {
      await client.request<PingResult>('ping');
      return;
    } catch (error) {
      lastError = error;
      await sleep(100);
    }
  }
  const detail = lastError instanceof Error ? lastError.message : String(lastError ?? '');
  throw new Error(detail ? `sidecar did not become ready: ${detail}` : 'sidecar did not become ready');
}

function resetRuntimeState(message?: string): void {
  clearResultTimer();
  clearOverlayMarks(true);
  confirmPillManager?.hide();
  confirmRequests.clear();
  clearBarSuppressTimer();
  barSuppressedForAction = false;
  barSuppressedWasVisible = false;
  runtime.voiceState = 'idle';
  runtime.transcript = undefined;
  runtime.voiceError = undefined;
  runtime.taskState = 'idle';
  runtime.currentStep = undefined;
  runtime.approvalPending = 0;
  runtime.approvalName = undefined;
  runtime.approval = undefined;
  runtime.error = undefined;
  runtime.taskStartedAt = undefined;
  runtime.result = undefined;
  if (message !== undefined) {
    runtime.sidecarMessage = message;
  }
  sendBarState();
  updateTrayMenu();
}

async function restartSidecar(nextSettings: AppSettings): Promise<void> {
  if (isTaskActive() || runtime.voiceState !== 'idle') {
    throw new Error('Cannot restart sidecar while a task or voice session is active');
  }
  lastStatus = { alive: false, message: 'restarting sidecar…' };
  runtime.sidecarAlive = false;
  runtime.sidecarMessage = lastStatus.message;
  mainWindow?.webContents.send(IPC.STATUS, lastStatus);
  sendBarState();
  await stopSidecar();
  currentSettings = nextSettings;
  sidecarConfig = null;
  resetRuntimeState('restarting sidecar…');
  startSidecar();
  await waitForSidecarPing();
  await refreshSidecarConfig();
}

async function runSmokeTest(): Promise<void> {
  const screenshotPath = (process.env.ICODE_DIVE_SMOKE_SCREENSHOT ?? '').trim();
  let failure: unknown = null;
  try {
    await waitForSidecarPing(15_000);
    if (!barWindow || barWindow.isDestroyed()) {
      throw new Error('Dive Bar window was not created');
    }
    const snapshot = settingsSnapshot();
    if (!snapshot.whisper.available) {
      throw new Error('bundled whisper.cpp assets were not found');
    }
    const deadline = Date.now() + 5000;
    let rendered = false;
    while (Date.now() < deadline) {
      try {
        rendered = await barWindow.webContents.executeJavaScript(
          "Boolean(document.querySelector('.bar-card'))",
        );
      } catch {
        rendered = false;
      }
      if (rendered) {
        break;
      }
      await sleep(100);
    }
    if (!rendered) {
      throw new Error('Dive Bar UI did not render');
    }
    if (screenshotPath) {
      await sleep(150);
      const image = await barWindow.webContents.capturePage();
      const png = image.toPNG();
      if (png.length === 0) {
        throw new Error('Dive Bar screenshot was empty');
      }
      fs.mkdirSync(path.dirname(screenshotPath), { recursive: true });
      fs.writeFileSync(screenshotPath, png);
    }
  } catch (error) {
    failure = error;
    console.error(
      `ICODE_DIVE_SMOKE_FAILED: ${error instanceof Error ? error.message : String(error)}`,
    );
  }
  if (!failure) {
    console.log('ICODE_DIVE_SMOKE_OK');
  }
  try {
    await shutdownAndQuit();
  } catch {
    // Best-effort cleanup before exiting the smoke run.
  }
  if (failure) {
    app.exit(1);
  }
}

async function shutdownAndQuit(): Promise<void> {
  if (quitting) {
    return;
  }
  quitting = true;
  clearResultTimer();
  clearBarSuppressTimer();
  stopActiveWindowPolling();
  setVoiceAwake(false);
  globalShortcut.unregisterAll();
  if (tray) {
    tray.destroy();
    tray = null;
  }
  const active = client;
  client = null;
  if (active) {
    active.removeAllListeners();
    await active.shutdown(2000);
  }
  onboardingCompleted = true;
  if (onboardingWindow && !onboardingWindow.isDestroyed()) {
    onboardingWindow.destroy();
    onboardingWindow = null;
  }
  previewEpoch += 1;
  clearPreviewOverlay();
  previewWindowInfo = null;
  activeDryRunPreviewId = null;
  previewSource = null;
  clearOverlayMarks(true);
  overlayManager?.dispose();
  overlayManager = null;
  confirmRequests.clear();
  confirmPillManager?.dispose();
  confirmPillManager = null;
  if (barWindow && !barWindow.isDestroyed()) {
    barWindow.destroy();
    barWindow = null;
  }
  app.quit();
}

function shouldShowOnboarding(): boolean {
  if (process.env.ICODE_DIVE_SMOKE === '1' || process.env.ICODE_DIVE_SKIP_ONBOARDING === '1') {
    return false;
  }
  return currentSettings?.onboardingComplete !== true;
}

function startDesktopUi(): void {
  createTray();
  showBarFocus();
  startActiveWindowPolling();
  try {
    if (!globalShortcut.isRegistered('Control+Alt+Space')) {
      globalShortcut.register('Control+Alt+Space', () => {
        if (!consoleIsVisible()) {
          showBarFocus();
        }
      });
    }
  } catch {
    // Global shortcut is optional; tray and PTT remain available.
  }
}

async function createOnboardingWindow(firstRun: boolean): Promise<void> {
  if (onboardingWindow && !onboardingWindow.isDestroyed()) {
    onboardingWindow.show();
    onboardingWindow.focus();
    return;
  }
  onboardingFirstRun = firstRun;
  onboardingCompleted = false;
  const iconPath = resolveIconPath();
  const window = new BrowserWindow({
    width: 520,
    height: 600,
    center: true,
    resizable: false,
    minimizable: false,
    maximizable: false,
    fullscreenable: false,
    show: false,
    roundedCorners: true,
    autoHideMenuBar: true,
    title: 'iCode Dive Setup',
    backgroundColor: '#0b1220',
    ...(process.platform === 'darwin'
      ? { titleBarStyle: 'hiddenInset' as const, trafficLightPosition: { x: 12, y: 12 } }
      : { frame: false }),
    ...(iconPath ? { icon: iconPath } : {}),
    webPreferences: {
      preload: path.join(__dirname, '../preload/preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      backgroundThrottling: false,
    },
  });
  onboardingWindow = window;
  window.setMenuBarVisibility(false);
  window.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
  window.webContents.on('will-navigate', (event) => event.preventDefault());
  window.on('closed', () => {
    if (onboardingWindow === window) {
      onboardingWindow = null;
    }
    cancelPreviewFromClosedOnboarding();
    cancelVoiceFromClosedOnboarding();
    if (quitting || onboardingCompleted) {
      return;
    }
    if (onboardingFirstRun) {
      onboardingFirstRun = false;
      void shutdownAndQuit();
    } else if (!consoleIsVisible()) {
      showBarFocus();
    }
  });
  await window.loadFile(path.join(__dirname, '../renderer/onboarding.html'));
  if (!window.isDestroyed()) {
    window.show();
    window.focus();
  }
}

function finishOnboarding(): void {
  const window = onboardingWindow;
  if (!window || window.isDestroyed()) {
    return;
  }
  const wasFirstRun = onboardingFirstRun;
  onboardingCompleted = true;
  onboardingFirstRun = false;
  onboardingWindow = null;
  window.close();
  if (wasFirstRun || !consoleIsVisible()) {
    startDesktopUi();
  } else {
    createTray();
  }
}

async function openOnboardingFromSettings(): Promise<void> {
  if (onboardingWindow && !onboardingWindow.isDestroyed()) {
    onboardingWindow.show();
    onboardingWindow.focus();
    return;
  }
  hideBarWindow();
  await createOnboardingWindow(false);
}

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on('second-instance', () => {
    if (onboardingWindow && !onboardingWindow.isDestroyed()) {
      onboardingWindow.show();
      onboardingWindow.focus();
    } else if (consoleIsVisible()) {
      mainWindow?.focus();
    } else {
      showBarFocus();
    }
  });

  app.whenReady().then(async () => {
    if (!app.isPackaged) {
      loadDevEnv(path.join(app.getAppPath(), '.env.local'));
    }
    dataDir = path.join(app.getPath('userData'), 'data');
    fs.mkdirSync(dataDir, { recursive: true });
    settingsFile = path.join(app.getPath('userData'), 'settings.json');
    secretStore = new SecretStore(path.join(app.getPath('userData'), 'secrets.json'));
    currentSettings = loadSettingsFile(settingsFile);

    configureMediaPermissions();
    registerIpc();
    overlayManager = new OverlayManager({
      preloadPath: path.join(__dirname, '../preload/overlay-preload.js'),
      htmlPath: path.join(__dirname, '../renderer/overlay.html'),
      contentProtection: contentProtectionEnabled(),
    });
    confirmPillManager = new ConfirmPillManager({
      preloadPath: path.join(__dirname, '../preload/pill-preload.js'),
      htmlPath: path.join(__dirname, '../renderer/pill.html'),
      contentProtection: contentProtectionEnabled(),
    });
    startSidecar();
    await createWindow();
    try {
      await createBarWindow();
    } catch {
      // Dive Bar is optional; the app remains usable without it.
    }
    if (shouldShowOnboarding()) {
      await createOnboardingWindow(true);
    } else {
      startDesktopUi();
    }

    const handleDisplayChange = () => {
      clampBarToDisplays();
      overlayManager?.handleDisplayChange();
      confirmPillManager?.handleDisplayChange();
    };
    screen.on('display-metrics-changed', handleDisplayChange);
    screen.on('display-added', handleDisplayChange);
    screen.on('display-removed', handleDisplayChange);

    app.on('activate', () => {
      if (onboardingWindow && !onboardingWindow.isDestroyed()) {
        onboardingWindow.show();
        onboardingWindow.focus();
      } else if (consoleIsVisible()) {
        mainWindow?.focus();
      } else {
        showBarFocus();
      }
    });

    if (process.env.ICODE_DIVE_SMOKE === '1') {
      void runSmokeTest();
    }
  });
}

app.on('will-quit', () => {
  globalShortcut.unregisterAll();
});

app.on('window-all-closed', () => {
  if (!tray && process.platform !== 'darwin') {
    void shutdownAndQuit();
  }
});

app.on('before-quit', (event) => {
  if (!quitting) {
    event.preventDefault();
    void shutdownAndQuit();
  }
});
