import type { Locale } from './i18n';

export type OverlayMarkKind = 'click' | 'scroll' | 'drag' | 'mark';

export type OverlayTone = 'action' | 'note' | 'review';

export interface OverlayMark {
  id: string;
  kind: OverlayMarkKind;
  x: number;
  y: number;
  toX?: number;
  toY?: number;
  label?: string;
  tone?: OverlayTone;
  createdAt: number;
}

export interface OverlayClear {
  ids?: string[];
  all?: boolean;
}

export interface OverlayApi {
  readonly locale: Locale;
  onMark(listener: (mark: OverlayMark) => void): () => void;
  onClear(listener: (clear: OverlayClear) => void): () => void;
  onLocaleChange(listener: (locale: Locale) => void): () => void;
}
