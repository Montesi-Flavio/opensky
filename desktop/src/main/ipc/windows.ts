import { ipcMain } from 'electron';
import { IPC } from '../../shared/ipc';
import type { ConsoleSection } from '../../shared/bar';
import type { WindowManager } from '../windowManager';

export interface WindowsIpcOptions {
  windows: WindowManager;
  setPillHeight(height: number): void;
}

export function registerWindowsIpc(options: WindowsIpcOptions): void {
  const windows = options.windows;

  ipcMain.on(IPC.WINDOW_MINIMIZE, (event) => {
    const window = windows.windowForSender(event.sender);
    if (window && window.isMinimizable()) {
      window.minimize();
    }
  });
  ipcMain.on(IPC.WINDOW_TOGGLE_MAXIMIZE, (event) => {
    const window = windows.windowForSender(event.sender);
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
    const window = windows.windowForSender(event.sender);
    if (window) {
      window.close();
    }
  });
  ipcMain.handle(IPC.WINDOW_IS_MAXIMIZED, (event) => {
    const window = windows.windowForSender(event.sender);
    return window ? window.isMaximized() : false;
  });

  ipcMain.handle(IPC.BAR_STATE_GET, () => windows.buildBarState());
  ipcMain.on(IPC.BAR_RESIZE, (event, width: number, height: number) => {
    if (windows.windowKindOf(event.sender) === 'bar') {
      windows.resizeBar(width, height);
    }
  });
  ipcMain.on(IPC.BAR_DRAG_START, (event, offsetX: number, offsetY: number) => {
    if (windows.windowKindOf(event.sender) === 'bar') {
      windows.startBarDrag(offsetX, offsetY);
    }
  });
  ipcMain.on(IPC.BAR_DRAG_END, (event) => {
    if (windows.windowKindOf(event.sender) === 'bar') {
      windows.endBarDrag();
    }
  });
  ipcMain.on(IPC.PILL_RESIZE, (_event, height: number) => {
    if (typeof height === 'number') {
      options.setPillHeight(height);
    }
  });
  ipcMain.on(IPC.BAR_HIDE, () => windows.hideBarWindow());
  ipcMain.on(IPC.BAR_FOCUS, () => windows.showBarFocus());
  ipcMain.on(IPC.BAR_OPEN_CONSOLE, (_event, section: ConsoleSection) => {
    if (section === 'task' || section === 'history' || section === 'settings') {
      windows.showMainWindow(section);
    }
  });
  ipcMain.on(IPC.BAR_QUIT, (event) => {
    if (windows.windowKindOf(event.sender) === 'bar') {
      windows.requestQuit();
    }
  });
  ipcMain.on(IPC.BAR_SET_CLICK_THROUGH, (event, enabled: boolean) => {
    if (windows.windowKindOf(event.sender) === 'bar') {
      windows.setBarClickThrough(enabled === true);
    }
  });
  ipcMain.on(IPC.BAR_TOOLTIP, (event, visible: boolean) => {
    if (windows.windowKindOf(event.sender) === 'bar') {
      windows.setBarTooltipVisible(visible === true);
    }
  });
  ipcMain.on(IPC.ONBOARDING_OPEN, () => {
    void windows.openOnboardingFromSettings();
  });
  ipcMain.on(IPC.ONBOARDING_FINISH, (event) => {
    if (windows.windowKindOf(event.sender) === 'onboarding') {
      windows.finishOnboarding();
    }
  });
}
