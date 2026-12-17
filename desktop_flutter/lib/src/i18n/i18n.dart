import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';

import 'messages_en.dart';
import 'messages_fork.dart';
import 'messages_it.dart';
import 'messages_zh_cn.dart';

// Port of desktop/src/shared/i18n/index.ts and renderer/i18n/I18nProvider.tsx.
// Message keys and texts come from the Electron catalogs (tool/gen_i18n.mjs).

export 'messages_en.dart' show messagesEn;
export 'messages_it.dart' show messagesIt;
export 'messages_zh_cn.dart' show messagesZhCn;

enum DiveLocale {
  en('en'),
  zhCn('zh-CN'),

  /// Fork addition: not in the Electron catalogs (see messages_it.dart).
  it('it');

  const DiveLocale(this.code);

  /// The canonical id, also stored as the `language` setting.
  final String code;
}

/// Values of the `language` setting: follow the OS, or a fixed locale.
const languageSettings = ['system', 'en', 'zh-CN', 'it'];

bool isLanguageSetting(Object? value) => value is String && languageSettings.contains(value);

/// The catalogs: the generated upstream ones plus this fork's own messages.
final Map<DiveLocale, Map<String, String>> messages = Map.unmodifiable({
  DiveLocale.en: {...messagesEn, ...forkMessagesEn},
  DiveLocale.zhCn: {...messagesZhCn, ...forkMessagesZhCn},
  DiveLocale.it: {...messagesIt, ...forkMessagesIt},
});

/// A concrete locale value (from settings or a popup message) in its canonical
/// form, or null when it is not a supported locale.
DiveLocale? normalizeLocale(Object? value) {
  if (value is! String) return null;
  final trimmed = value.trim();
  for (final locale in DiveLocale.values) {
    if (locale.code == trimmed) return locale;
  }
  final lower = trimmed.toLowerCase();
  if (lower == 'en' || lower.startsWith('en-') || lower.startsWith('en_')) return DiveLocale.en;
  if (lower == 'zh' || lower.startsWith('zh-') || lower.startsWith('zh_')) return DiveLocale.zhCn;
  if (isItalianLocale(trimmed)) return DiveLocale.it;
  return null;
}

bool isChineseLocale(String? raw) {
  final normalized = (raw ?? '').trim().toLowerCase().replaceAll('_', '-');
  return normalized == 'zh' || normalized.startsWith('zh-');
}

/// An Italian OS locale such as `it`, `it-IT` or `it_IT.UTF-8`.
bool isItalianLocale(String? raw) {
  final normalized = (raw ?? '').trim().toLowerCase().replaceAll('_', '-');
  return normalized == 'it' || normalized.startsWith('it-') || normalized.startsWith('it.');
}

/// The effective UI locale for the `language` setting: `system` maps any
/// Chinese OS locale to zh-CN, any Italian one to it (fork addition) and
/// everything else to English.
DiveLocale resolveLocale(String? language, String? systemLocale) {
  if (language == 'en') return DiveLocale.en;
  if (language == 'zh-CN') return DiveLocale.zhCn;
  if (language == 'it') return DiveLocale.it;
  if (isChineseLocale(systemLocale)) return DiveLocale.zhCn;
  if (isItalianLocale(systemLocale)) return DiveLocale.it;
  return DiveLocale.en;
}

/// The OS locale as a tag such as `zh-CN` (the first preferred locale).
String systemLocaleTag() {
  final locale = WidgetsBinding.instance.platformDispatcher.locale;
  return locale.toLanguageTag();
}

typedef MessageParams = Map<String, Object>;

final _placeholder = RegExp(r'\{(\w+)\}');

String interpolate(String template, [MessageParams? params]) {
  if (params == null || params.isEmpty) return template;
  return template.replaceAllMapped(_placeholder, (match) {
    final value = params[match.group(1)];
    return value == null ? match.group(0)! : '$value';
  });
}

String translate(DiveLocale locale, String key, [MessageParams? params]) {
  final template = messages[locale]?[key] ?? messages[DiveLocale.en]![key] ?? key;
  return interpolate(template, params);
}

/// `t(key, params)` for one locale.
@immutable
class Translator {
  const Translator(this.locale);

  static const english = Translator(DiveLocale.en);

  final DiveLocale locale;

  String call(String key, [MessageParams? params]) => translate(locale, key, params);

  @override
  bool operator ==(Object other) => other is Translator && other.locale == locale;

  @override
  int get hashCode => locale.hashCode;
}

/// Provides the current [Translator] to the widget tree (like I18nProvider).
class DiveI18n extends InheritedWidget {
  const DiveI18n({super.key, required this.translator, required super.child});

  final Translator translator;

  /// The nearest translator; English when there is none (e.g. in tests).
  static Translator of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<DiveI18n>()?.translator ?? Translator.english;

  @override
  bool updateShouldNotify(DiveI18n oldWidget) => translator != oldWidget.translator;
}

/// Rebuilds [child] in [locale] whenever it changes.
class DiveI18nScope extends StatelessWidget {
  const DiveI18nScope({super.key, required this.locale, required this.child});

  final ValueListenable<DiveLocale> locale;
  final Widget child;

  @override
  Widget build(BuildContext context) => ValueListenableBuilder<DiveLocale>(
        valueListenable: locale,
        builder: (context, value, child) => DiveI18n(translator: Translator(value), child: child!),
        child: child,
      );
}

extension DiveI18nContext on BuildContext {
  /// Shorthand for [DiveI18n.of].
  Translator get t => DiveI18n.of(this);
}

String _two(int value) => value.toString().padLeft(2, '0');

const _shortMonths = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const _shortMonthsIt = ['gen', 'feb', 'mar', 'apr', 'mag', 'giu', 'lug', 'ago', 'set', 'ott', 'nov', 'dic'];

/// "Mar 4" / "3月4日" / "4 mar", like `toLocaleDateString(locale, {month: 'short', day})`.
String formatMonthDay(DateTime date, DiveLocale locale) {
  final local = date.toLocal();
  return switch (locale) {
    DiveLocale.en => '${_shortMonths[local.month - 1]} ${local.day}',
    DiveLocale.zhCn => '${local.month}月${local.day}日',
    DiveLocale.it => '${local.day} ${_shortMonthsIt[local.month - 1]}',
  };
}

/// A wall-clock time like `toLocaleTimeString(locale)`: "8:34:56 PM" in
/// English, "20:34:56" in Chinese and Italian. [seconds] false gives the
/// `{hour: '2-digit', minute: '2-digit'}` form ("08:34 PM" / "20:34") that
/// upstream's `formatClock` uses.
String formatTime(DateTime date, DiveLocale locale, {bool seconds = true}) {
  final local = date.toLocal();
  final suffix = seconds ? ':${_two(local.second)}' : '';
  if (locale == DiveLocale.en) {
    final hour12 = local.hour % 12 == 0 ? 12 : local.hour % 12;
    final hour = seconds ? '$hour12' : _two(hour12);
    return '$hour:${_two(local.minute)}$suffix ${local.hour < 12 ? 'AM' : 'PM'}';
  }
  return '${_two(local.hour)}:${_two(local.minute)}$suffix';
}

/// "Mar 4, 02:05 PM" / "3月4日 14:05" / "4 mar, 14:05", like
/// `toLocaleString(locale, {month: 'short', day, hour: '2-digit', minute})`.
String formatDateTime(DateTime date, DiveLocale locale) {
  final local = date.toLocal();
  final time = formatTime(local, locale, seconds: false);
  return switch (locale) {
    DiveLocale.en => '${formatMonthDay(local, locale)}, $time',
    DiveLocale.zhCn => '${formatMonthDay(local, locale)} $time',
    DiveLocale.it => '${formatMonthDay(local, locale)}, $time',
  };
}

/// UI fonts tried after the primary one; the CJK faces keep Simplified
/// Chinese glyphs from falling back to a Japanese font.
const cjkFontFallback = ['Microsoft YaHei UI', 'Microsoft YaHei', 'PingFang SC', 'Noto Sans CJK SC'];
