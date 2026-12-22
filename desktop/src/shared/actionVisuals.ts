import { translate, type Locale } from './i18n';
import type { ActionReport, LiveEvent } from './rpc';
import type { OverlayActionKind, OverlayActionOutcome } from './overlay';

/** Maps a sidecar tool name onto the overlay action visual family. */
export function overlayActionKindForTool(name: string | undefined): OverlayActionKind | null {
  switch ((name ?? '').trim().toLowerCase()) {
    case 'click':
      return 'click';
    case 'scroll':
      return 'scroll';
    case 'drag':
      return 'drag';
    case 'type':
      return 'type';
    case 'press':
      return 'press';
    case 'open_url':
    case 'open_app':
      return 'open';
    default:
      return null;
  }
}

/**
 * Human label shown during the action animation. Falls back to the same
 * localized wording used by the approval pill.
 */
export function overlayActionLabel(
  name: string,
  input: unknown,
  report: ActionReport | undefined,
  locale: Locale,
  describeApproval: (name: string, input: unknown, locale: Locale) => string,
): string {
  const base = describeApproval(name, input, locale).trim();
  if (name.trim().toLowerCase() === 'scroll' && report?.amount && report.amount > 0) {
    return translate(locale, 'overlay.action.scrollDetail', {
      action: base,
      amount: report.amount,
    });
  }
  return base;
}

export interface OverlayResultInfo {
  outcome: OverlayActionOutcome;
  label: string;
}

/** Turns a tool_result event into the short visual result shown on the overlay. */
export function classifyOverlayResult(event: LiveEvent, locale: Locale): OverlayResultInfo {
  const ok = event.ok === true;
  if (ok) {
    if (event.verdict?.kind === 'contradicted') {
      return { outcome: 'warning', label: translate(locale, 'overlay.result.warning') };
    }
    return { outcome: 'success', label: translate(locale, 'overlay.result.success') };
  }
  const status = (event.status ?? '').trim().toLowerCase();
  const error = (event.error ?? '').trim().toLowerCase();
  if (status === 'cancelled') {
    if (error.includes('user took over')) {
      return { outcome: 'takeover', label: translate(locale, 'overlay.result.takeover') };
    }
    return { outcome: 'cancelled', label: translate(locale, 'overlay.result.cancelled') };
  }
  if (error.includes('approval denied') || error.includes('policy denied')) {
    return { outcome: 'error', label: translate(locale, 'overlay.result.denied') };
  }
  if (
    status === 'rejected' &&
    (error.includes('stale observation') ||
      error.includes('stale_target') ||
      error.includes('stale_element') ||
      error.includes('screen changed') ||
      error.includes('window geometry changed') ||
      error.includes('active window changed'))
  ) {
    return { outcome: 'error', label: translate(locale, 'overlay.result.stale') };
  }
  if (status === 'rejected') {
    return { outcome: 'error', label: translate(locale, 'overlay.result.rejected') };
  }
  return { outcome: 'error', label: translate(locale, 'overlay.result.failed') };
}

const KEYCAP_NAMES: Record<string, string> = {
  control: 'Ctrl',
  ctrl: 'Ctrl',
  shift: 'Shift',
  alt: 'Alt',
  option: 'Alt',
  escape: 'Esc',
  esc: 'Esc',
  return: 'Enter',
  enter: 'Enter',
  tab: 'Tab',
  space: 'Space',
  backspace: 'Backspace',
  delete: 'Delete',
  del: 'Delete',
  up: '↑',
  down: '↓',
  left: '←',
  right: '→',
  command: 'Cmd',
  cmd: 'Cmd',
  meta: 'Meta',
  win: 'Win',
  primary: 'Ctrl',
};

/** Formats a normalized key name for the keyboard HUD keycap. */
export function formatKeycap(key: string): string {
  const normalized = key.trim().toLowerCase();
  if (!normalized) {
    return '';
  }
  if (KEYCAP_NAMES[normalized]) {
    return KEYCAP_NAMES[normalized];
  }
  if (normalized.length === 1) {
    return normalized.toUpperCase();
  }
  return normalized.charAt(0).toUpperCase() + normalized.slice(1);
}
