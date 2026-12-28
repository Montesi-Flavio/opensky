import { app, globalShortcut, screen, session } from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import { loadDevEnv } from './env';
import { OverlayManager } from './overlay';
import { ConfirmPillManager } from './confirmPill';
import { SettingsService } from './settingsService';
import { SidecarSupervisor } from './sidecarSupervisor';
import { WindowManager } from './windowManager';
import { ApprovalCoordinator } from './approvalCoordinator';
import { LiveController } from './liveController';
import { UpdaterService } from './updater';
import { registerIpc } from './ipc';
import { localizeSidecarMessage } from '../shared/i18n/errors';
import type { MessageKey, MessageParams } from '../shared/i18n';
import type { LiveEvent, SidecarStatus } from '../shared/rpc';

app.commandLine.appendSwitch('autoplay-policy', 'no-user-gesture-required');

interface AppServices {
  dataDir: string;
  logsDir: string;
  settings: SettingsService;
  supervisor: SidecarSupervisor;
  windows: WindowManager;
  live: LiveController;
  approvals: ApprovalCoordinator;
  updater: UpdaterService;
  overlayManager: OverlayManager;
  confirmPillManager: ConfirmPillManager;
}

let services: AppServices | null = null;
let quitting = false;

function systemLocale(): string {
  try {
    return app.getSystemLocale() || app.getLocale();
  } catch {
    return app.getLocale();
  }
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function createServices(): AppServices {
  const userDataDir = app.getPath('userData');
  const dataDir = path.join(userDataDir, 'data');
  const logsDir = path.join(userDataDir, 'logs');
  fs.mkdirSync(dataDir, { recursive: true });

  let settings!: SettingsService;
  let supervisor!: SidecarSupervisor;
  let windows!: WindowManager;
  let live!: LiveController;
  let approvals!: ApprovalCoordinator;
  let updater!: UpdaterService;
  let overlayManager!: OverlayManager;

  const error = (key: MessageKey, params?: MessageParams): Error =>
    settings.localizedError(key, params);

  settings = new SettingsService({
    userDataDir,
    dataDir,
    systemLocale,
    error,
    isLiveActive: () => live.isActive(),
    restartSidecar: async () => {
      await supervisor.restart(() => {
        live.resetRuntimeState();
        windows.handleSidecarStatus(supervisor.status());
      });
    },
    onLocaleChanged: (locale) => windows.applyLocale(locale),
    onContentProtectionChanged: (enabled) => windows.applyContentProtection(enabled),
    onActionFeedbackChanged: (mode) => overlayManager.setActionFeedback(mode),
  });

  overlayManager = new OverlayManager({
    preloadPath: path.join(__dirname, '../preload/overlay-preload.js'),
    htmlPath: path.join(__dirname, '../renderer/overlay.html'),
    contentProtection: settings.contentProtectionEnabled(),
    actionFeedback: settings.current().actionFeedback,
    getLocale: () => settings.locale(),
  });
  const confirmPillManager = new ConfirmPillManager({
    preloadPath: path.join(__dirname, '../preload/pill-preload.js'),
    htmlPath: path.join(__dirname, '../renderer/pill.html'),
    contentProtection: settings.contentProtectionEnabled(),
    getLocale: () => settings.locale(),
  });

  windows = new WindowManager({
    settings: () => settings.current(),
    locale: () => settings.locale(),
    status: () => supervisor.status(),
    sidecarConfig: () => supervisor.configuration(),
    queryActiveWindow: () => supervisor.queryActiveWindow(),
    contentProtectionEnabled: () => settings.contentProtectionEnabled(),
    isLiveActive: () => live.isActive(),
    isQuitting: () => quitting,
    overlayManager,
    confirmPillManager,
    uiStateFile: path.join(userDataDir, 'ui-state.json'),
    onQuit: () => {
      void shutdownAndQuit();
    },
  });

  updater = new UpdaterService({
    userDataDir,
    logsDir,
    isPackaged: app.isPackaged,
    resourcesPath: process.resourcesPath,
    currentVersion: app.getVersion(),
    broadcast: (state) => windows.broadcastUpdateState(state),
    prepareForInstall: () => prepareForUpdateInstall(),
  });

  supervisor = new SidecarSupervisor({
    dataDir,
    userDataDir,
    error,
    locale: () => settings.locale(),
    getSettings: () => settings.current(),
    getLiveApiKey: () => settings.liveApiKey(),
    getPlannerApiKey: () => settings.plannerApiKey(),
    getDeepSeekApiKey: () => settings.deepseekApiKey(),
    getQwenApiKey: () => settings.qwenApiKey(),
    getClaudeApiKey: () => settings.claudeApiKey(),
    onStatus: (status: SidecarStatus) => {
      if (!status.alive) {
        live.handleRuntimeOffline();
      }
      windows.handleSidecarStatus(status);
    },
    onLiveEvent: (event: LiveEvent) => live.handleEvent(event),
    onConfigChanged: () => windows.sendBarState(),
  });

  approvals = new ApprovalCoordinator({
    request: (method, params) => supervisor.request(method, params),
    previousWindowId: () => windows.previousWindow(),
    hidePillForRequest: (requestId) => windows.hidePillForRequest(requestId),
    prepareForApproval: () => windows.prepareForApproval(),
    error,
  });

  live = new LiveController({
    windows,
    overlayManager,
    confirmPillManager,
    approvals,
    locale: () => settings.locale(),
    localizeMessage: (value) => localizeSidecarMessage(value, settings.locale()),
  });

  return {
    dataDir,
    logsDir,
    settings,
    supervisor,
    windows,
    live,
    approvals,
    updater,
    overlayManager,
    confirmPillManager,
  };
}

async function disposeServices(active: AppServices): Promise<void> {
  active.windows.stopActiveWindowPolling();
  globalShortcut.unregisterAll();
  active.live.dispose();
  active.windows.shutdownCleanup();
  active.overlayManager.dispose();
  active.approvals.clear();
  active.confirmPillManager.dispose();
  active.updater.dispose();
  await active.supervisor.shutdown();
}

async function shutdownAndQuit(): Promise<void> {
  if (quitting) {
    return;
  }
  quitting = true;
  const active = services;
  if (active) {
    await disposeServices(active);
    services = null;
  }
  app.quit();
}

async function prepareForUpdateInstall(): Promise<void> {
  if (quitting) {
    return;
  }
  quitting = true;
  const active = services;
  if (active) {
    await disposeServices(active);
    services = null;
  }
}

async function runSmokeTest(): Promise<void> {
  const screenshotPath = (process.env.ICODE_DIVE_SMOKE_SCREENSHOT ?? '').trim();
  let failure: unknown = null;
  try {
    const active = services;
    if (!active) {
      throw new Error('desktop services were not initialized');
    }
    await active.supervisor.waitForPing(15_000);
    const barWindow = active.windows.barWindowOrNull();
    if (!barWindow || barWindow.isDestroyed()) {
      throw new Error('Dive Bar window was not created');
    }
    const deadline = Date.now() + 5000;
    let rendered = false;
    while (Date.now() < deadline) {
      try {
        rendered = await barWindow.webContents.executeJavaScript(
          "Boolean(document.querySelector('.orb-stage'))",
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
    // Best-effort cleanup.
  }
  if (failure) {
    app.exit(1);
  }
}

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on('second-instance', () => {
    services?.windows.focusPrimaryWindow();
  });

  app.whenReady().then(async () => {
    if (!app.isPackaged) {
      loadDevEnv(path.join(app.getAppPath(), '.env.local'));
    }
    const active = createServices();
    services = active;
    active.windows.configureMediaPermissions(session.defaultSession);
    registerIpc({
      windows: active.windows,
      settings: active.settings,
      supervisor: active.supervisor,
      approvals: active.approvals,
      updater: active.updater,
      dataDir: active.dataDir,
      logsDir: active.logsDir,
      locale: () => active.settings.locale(),
      setPillHeight: (height) => active.confirmPillManager.setHeight(height),
      error: (key, params) => active.settings.localizedError(key, params),
    });
    active.supervisor.start();
    await active.windows.createMainWindow();
    try {
      await active.windows.createBarWindow();
    } catch {
      // Dive Bar is optional; the app remains usable without it.
    }
    if (active.windows.shouldShowOnboarding()) {
      await active.windows.createOnboardingWindow(true);
    } else {
      active.windows.startDesktopUi();
    }
    active.updater.start();

    const handleDisplayChange = () => active.windows.handleDisplayChange();
    screen.on('display-metrics-changed', handleDisplayChange);
    screen.on('display-added', handleDisplayChange);
    screen.on('display-removed', handleDisplayChange);

    app.on('browser-window-focus', () => active.settings.refreshSystemLocale());
    app.on('activate', () => {
      active.settings.refreshSystemLocale();
      active.windows.focusPrimaryWindow();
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
  if (!services?.windows.hasTray() && process.platform !== 'darwin') {
    void shutdownAndQuit();
  }
});

app.on('before-quit', (event) => {
  if (!quitting) {
    event.preventDefault();
    void shutdownAndQuit();
  }
});
