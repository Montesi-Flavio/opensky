import type { Locale } from './i18n';

export type ConsoleSection = 'task' | 'history' | 'settings';

export type BarAnchor = 'bottom-right' | 'bottom-left' | 'top-right' | 'top-left';

export interface BarState {
  sidecarAlive: boolean;
  sidecarMessage?: string;
  identity: {
    model?: string;
    policy?: string;
  };
  anchor: BarAnchor;
  updatedAt: number;
}

export interface BarWindowApi {
  readonly locale: Locale;
  getState(): Promise<BarState>;
  resize(width: number, height: number): void;
  dragStart(offsetX: number, offsetY: number): void;
  dragEnd(): void;
  hide(): void;
  focus(): void;
  openConsole(section: ConsoleSection): void;
  quit(): void;
  setClickThrough(enabled: boolean): void;
  setTooltipVisible(visible: boolean): void;
  onState(listener: (state: BarState) => void): () => void;
  onFocusInput(listener: () => void): () => void;
  onToggleListening(listener: () => void): () => void;
  onLocaleChange(listener: (locale: Locale) => void): () => void;
}
