/// <reference types="vite/client" />

import type { DiveApi } from '../shared/rpc';
import type { BarWindowApi } from '../shared/bar';

declare global {
  interface Window {
    dive: DiveApi;
    diveBar: BarWindowApi;
  }
}

export {};
