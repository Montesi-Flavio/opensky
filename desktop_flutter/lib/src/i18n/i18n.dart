import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';

import 'messages_en.dart';
import 'messages_fork.dart';
import 'messages_zh_cn.dart';

// Port of desktop/src/shared/i18n/index.ts and renderer/i18n/I18nProvider.tsx.
// Message keys and texts come from the Electron catalogs (tool/gen_i18n.mjs).

export 'messages_en.dart' show messagesEn;
export 'messages_zh_cn.dart' show messagesZhCn;

enum DiveLocale {
  en('en'),
  zhCn('zh-CN');

  const DiveLocale(this.code);

  /// The canonical id, also stored as the `language` setting.
  final String code;
}

/// Values of the `language` setting: follow the OS, or a fixed locale.
const languageSettings = ['system', 'en', 'zh-CN'];

bool isLanguageSetting(Object? value) => value is String && languageSettings.contains(value);

/// The catalogs: the generated upstream ones plus this fork's own messages.
final Map<DiveLocale, Map<String, String>> messages = Map.unmodifiable({
  DiveLocale.en: {...messagesEn, ...forkMessagesEn},
  DiveLocale.zhCn: {...messagesZhCn, ...forkMessagesZhCn},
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
  return null;
}

bool isChineseLocale(String? raw) {
  final normalized = (raw ?? '').trim().toLowerCase().replaceAll('_', '-');
  return normalized == 'zh' || normalized.startsWith('zh-');
}

/// The effective UI locale for the `language` setting: `system` maps any
/// Chinese OS locale to zh-CN and everything else to English.
DiveLocale resolveLocale(String? language, String? systemLocale) {
  if (language == 'en') return DiveLocale.en;
  if (language == 'zh-CN') return DiveLocale.zhCn;
  return isChineseLocale(systemLocale) ? DiveLocale.zhCn : DiveLocale.en;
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

/// "Mar 4" / "3月4日", like `toLocaleDateString(locale, {month: 'short', day})`.
String formatMonthDay(DateTime date, DiveLocale locale) {
  final local = date.toLocal();
  return switch (locale) {
    DiveLocale.en => '${_shortMonths[local.month - 1]} ${local.day}',
    DiveLocale.zhCn => '${local.month}月${local.day}日',
  };
}

/// "Mar 4, 14:05" / "3月4日 14:05", like
/// `toLocaleString(locale, {month: 'short', day, hour: '2-digit', minute})`.
String formatDateTime(DateTime date, DiveLocale locale) {
  final local = date.toLocal();
  final time = '${_two(local.hour)}:${_two(local.minute)}';
  return switch (locale) {
    DiveLocale.en => '${formatMonthDay(local, locale)}, $time',
    DiveLocale.zhCn => '${formatMonthDay(local, locale)} $time',
  };
}

/// UI fonts tried after the primary one; the CJK faces keep Simplified
/// Chinese glyphs from falling back to a Japanese font.
const cjkFontFallback = ['Microsoft YaHei UI', 'Microsoft YaHei', 'PingFang SC', 'Noto Sans CJK SC'];
