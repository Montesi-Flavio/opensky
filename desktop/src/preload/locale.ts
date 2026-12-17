import { ipcRenderer } from 'electron';
import { IPC } from '../shared/ipc';
import { localeFromArgv, normalizeLocale, type Locale } from '../shared/i18n';

/** Reads the resolved locale that the main process passed via additionalArguments. */
export function readBootLocale(): Locale {
  return localeFromArgv(process.argv) ?? 'en';
}

export function subscribeLocale(listener: (locale: Locale) => void): () => void {
  const handler = (_event: Electron.IpcRendererEvent, value: unknown) => {
    const locale = normalizeLocale(value);
    if (locale) {
      listener(locale);
    }
  };
  ipcRenderer.on(IPC.LOCALE_CHANGED, handler);
  return () => ipcRenderer.removeListener(IPC.LOCALE_CHANGED, handler);
}
