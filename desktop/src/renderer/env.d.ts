/// <reference types="vite/client" />

import type { DiveApi } from '../shared/rpc';
import type { BarWindowApi } from '../shared/bar';
import type { OverlayApi } from '../shared/overlay';
import type { PillApi } from '../shared/pill';

declare global {
  interface Window {
    dive: DiveApi;
    diveBar: BarWindowApi;
    overlay: OverlayApi;
    pill: PillApi;
  }
}

export {};
