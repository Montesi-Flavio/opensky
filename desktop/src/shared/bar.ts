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
  getState(): Promise<BarState>;
  resize(height: number): void;
  hide(): void;
  focus(): void;
  openConsole(section: ConsoleSection): void;
  setClickThrough(enabled: boolean): void;
  onState(listener: (state: BarState) => void): () => void;
  onFocusInput(listener: () => void): () => void;
}
