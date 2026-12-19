import type { Locale } from './i18n';

export type ConsoleSection = 'task' | 'history' | 'settings';

export interface BarState {
  sidecarAlive: boolean;
  sidecarMessage?: string;
  identity: {
    model?: string;
    policy?: string;
  };
  updatedAt: number;
}

export interface BarWindowApi {
  readonly locale: Locale;
  getState(): Promise<BarState>;
  resize(height: number): void;
  hide(): void;
  focus(): void;
  openConsole(section: ConsoleSection): void;
  setClickThrough(enabled: boolean): void;
  onState(listener: (state: BarState) => void): () => void;
  onFocusInput(listener: () => void): () => void;
  onToggleListening(listener: () => void): () => void;
  onLocaleChange(listener: (locale: Locale) => void): () => void;
}
