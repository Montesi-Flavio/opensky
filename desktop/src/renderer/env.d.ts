/// <reference types="vite/client" />

import type { DiveApi, HudState } from '../shared/rpc';

interface HudApi {
  onState(listener: (state: HudState) => void): () => void;
}

declare global {
  interface Window {
    dive: DiveApi;
    hud: HudApi;
  }
}

export {};
