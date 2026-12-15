/// <reference types="vite/client" />

import type { DiveApi } from '../shared/rpc';

declare global {
  interface Window {
    dive: DiveApi;
  }
}

export {};
