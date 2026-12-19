// Keyboard shortcuts shared by the Electron main process (globalShortcut) and
// renderers (local keydown fallback + shortcut hints).

export const LISTEN_TOGGLE_ACCELERATOR = 'CommandOrControl+Shift+Space';
export const SHOW_BAR_ACCELERATOR = 'Control+Alt+Space';

export interface ShortcutKeyEvent {
  key: string;
  code?: string;
  ctrlKey?: boolean;
  metaKey?: boolean;
  shiftKey?: boolean;
  altKey?: boolean;
}

/** True when the key event is Ctrl/⌘+Shift+Space (without Alt). */
export function isListeningToggleKey(event: ShortcutKeyEvent): boolean {
  if (!(event.ctrlKey || event.metaKey) || !event.shiftKey || event.altKey) {
    return false;
  }
  return event.code === 'Space' || event.key === ' ' || event.key === 'Spacebar';
}

/** Short display label for the global listening toggle shortcut. */
export function listeningToggleLabel(platform: string): string {
  return platform === 'darwin' ? '⌘⇧Space' : 'Ctrl+Shift+Space';
}
