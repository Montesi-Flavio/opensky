import type { Locale } from './i18n';
import type { ActionFeedbackMode } from './settings';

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

export type OverlayActionKind =
  | 'click'
  | 'scroll'
  | 'drag'
  | 'type'
  | 'press'
  | 'open'
  | 'approval';

export type OverlayActionOutcome = 'success' | 'warning' | 'error' | 'cancelled' | 'takeover';

export interface OverlayRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

/**
 * An in-flight AI action rendered on the overlay in display-local DIPs.
 * The real system cursor performs the input; this layer adds the glow, trail,
 * ripples, labels and keyboard/scroll HUD around it.
 */
export interface OverlayAction {
  id: string;
  kind: OverlayActionKind;
  label: string;
  x: number;
  y: number;
  fromX?: number;
  fromY?: number;
  toX?: number;
  toY?: number;
  cursorX?: number;
  cursorY?: number;
  bounds?: OverlayRect;
  button?: string;
  count?: number;
  direction?: string;
  amount?: number;
  keys?: string[];
  text?: string;
  durationMs?: number;
  glideMs?: number;
  /** True on the display that owns the action result/label for split drags. */
  primary?: boolean;
  createdAt: number;
}

export interface OverlayActionResult {
  id: string;
  outcome: OverlayActionOutcome;
  label: string;
}

export interface OverlayActionClear {
  ids?: string[];
  all?: boolean;
}

export interface OverlayApi {
  readonly locale: Locale;
  readonly actionFeedback: ActionFeedbackMode;
  onMark(listener: (mark: OverlayMark) => void): () => void;
  onClear(listener: (clear: OverlayClear) => void): () => void;
  onAction(listener: (action: OverlayAction) => void): () => void;
  onActionResult(listener: (result: OverlayActionResult) => void): () => void;
  onActionClear(listener: (clear: OverlayActionClear) => void): () => void;
  onActionFeedbackChange(listener: (mode: ActionFeedbackMode) => void): () => void;
  onLocaleChange(listener: (locale: Locale) => void): () => void;
}
