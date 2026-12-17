import {
  createContext,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';
import {
  createTranslator,
  translate,
  type Locale,
  type MessageKey,
  type Translate,
} from '../../shared/i18n';

interface I18nContextValue {
  locale: Locale;
  t: Translate;
  setLocale: (locale: Locale) => void;
}

const I18nContext = createContext<I18nContextValue | null>(null);

export interface I18nProviderProps {
  initialLocale: Locale;
  subscribe?: (listener: (locale: Locale) => void) => () => void;
  titleKey?: MessageKey;
  children: ReactNode;
}

export function I18nProvider({
  initialLocale,
  subscribe,
  titleKey,
  children,
}: I18nProviderProps) {
  const [locale, setLocale] = useState<Locale>(initialLocale);

  useEffect(() => {
    if (!subscribe) {
      return;
    }
    return subscribe((next) => setLocale(next));
  }, [subscribe]);

  useLayoutEffect(() => {
    document.documentElement.lang = locale;
    if (titleKey) {
      document.title = translate(locale, titleKey);
    }
  }, [locale, titleKey]);

  const value = useMemo<I18nContextValue>(
    () => ({
      locale,
      t: createTranslator(locale),
      setLocale,
    }),
    [locale],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const context = useContext(I18nContext);
  if (!context) {
    throw new Error('useI18n must be used within I18nProvider');
  }
  return context;
}
