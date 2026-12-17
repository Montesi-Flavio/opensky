import { en, type MessageKey } from './en';
import { zhCN } from './zh-CN';

export type Locale = 'en' | 'zh-CN';
export type LanguageSetting = 'system' | Locale;

export const LOCALES: readonly Locale[] = ['en', 'zh-CN'];
export const LANGUAGE_SETTINGS: readonly LanguageSetting[] = ['system', 'en', 'zh-CN'];

export const MESSAGES: Record<Locale, Record<MessageKey, string>> = {
  en,
  'zh-CN': zhCN,
};

export type MessageParams = Record<string, string | number>;
export type Translate = (key: MessageKey, params?: MessageParams) => string;

export { en, zhCN };
export type { MessageKey };

export function isLocale(value: unknown): value is Locale {
  return value === 'en' || value === 'zh-CN';
}

export function isLanguageSetting(value: unknown): value is LanguageSetting {
  return value === 'system' || value === 'en' || value === 'zh-CN';
}

/**
 * Accepts a concrete locale value from IPC or settings and returns it in the
 * canonical form, or null when it is not one of the supported locales.
 */
export function normalizeLocale(value: unknown): Locale | null {
  if (typeof value !== 'string') {
    return null;
  }
  const normalized = value.trim();
  if (isLocale(normalized)) {
    return normalized;
  }
  const lower = normalized.toLowerCase();
  if (lower === 'en' || lower.startsWith('en-') || lower.startsWith('en_')) {
    return 'en';
  }
  if (lower === 'zh' || lower.startsWith('zh-') || lower.startsWith('zh_')) {
    return 'zh-CN';
  }
  return null;
}

export function isChineseLocale(raw: string | undefined | null): boolean {
  const normalized = (raw ?? '').trim().toLowerCase().replace(/_/g, '-');
  return normalized === 'zh' || normalized.startsWith('zh-');
}

/**
 * Resolves the effective UI locale from the persisted language setting and the
 * OS locale. "system" maps any Chinese locale to zh-CN and everything else to
 * English.
 */
export function resolveLocale(
  language: LanguageSetting | string | undefined | null,
  systemLocale?: string | null,
): Locale {
  if (language === 'en' || language === 'zh-CN') {
    return language;
  }
  return isChineseLocale(systemLocale) ? 'zh-CN' : 'en';
}

export function interpolate(template: string, params?: MessageParams): string {
  if (!params) {
    return template;
  }
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match,
  );
}

export function translate(locale: Locale, key: MessageKey, params?: MessageParams): string {
  const table = MESSAGES[locale] ?? en;
  const template = table[key] ?? en[key] ?? key;
  return interpolate(template, params);
}

export function createTranslator(locale: Locale): Translate {
  return (key, params) => translate(locale, key, params);
}

export const LOCALE_ARG_PREFIX = '--icode-dive-locale=';

export function localeArgValue(locale: Locale): string {
  return `${LOCALE_ARG_PREFIX}${locale}`;
}

export function localeFromArgv(argv: readonly string[]): Locale | null {
  for (const arg of argv) {
    if (arg.startsWith(LOCALE_ARG_PREFIX)) {
      return normalizeLocale(arg.slice(LOCALE_ARG_PREFIX.length));
    }
  }
  return null;
}

function toDate(value: string | number | Date): Date | null {
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

export function formatDateTime(
  value: string | number | Date,
  locale: Locale,
  options: Intl.DateTimeFormatOptions = {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  },
): string {
  const date = toDate(value);
  if (!date) {
    return typeof value === 'string' ? value : '';
  }
  return date.toLocaleString(locale, options);
}

export function formatTime(
  value: string | number | Date,
  locale: Locale,
  options?: Intl.DateTimeFormatOptions,
): string {
  const date = toDate(value);
  if (!date) {
    return '—';
  }
  return date.toLocaleTimeString(locale, options);
}

export function formatClock(value: string | number | Date, locale: Locale): string {
  return formatTime(value, locale, { hour: '2-digit', minute: '2-digit' });
}

export function formatMonthDay(value: string | number | Date, locale: Locale): string {
  const date = toDate(value);
  if (!date) {
    return '—';
  }
  return date.toLocaleDateString(locale, { month: 'short', day: 'numeric' });
}
