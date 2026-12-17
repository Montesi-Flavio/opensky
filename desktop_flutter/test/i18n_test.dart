import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/i18n/i18n.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/run_model.dart';

final _placeholder = RegExp(r'\{(\w+)\}');

Set<String> _placeholders(String text) => _placeholder.allMatches(text).map((m) => m.group(1)!).toSet();

void main() {
  // Port of desktop/tests/i18n.test.ts (plus the Italian fork additions).
  test('system Chinese locales map to zh-CN and the rest to English', () {
    for (final tag in ['zh-CN', 'zh_CN', 'zh-TW', 'zh-Hans-CN', 'zh', 'ZH-cn']) {
      expect(resolveLocale('system', tag), DiveLocale.zhCn, reason: tag);
    }
    for (final tag in ['en-US', 'fr-FR', '', null]) {
      expect(resolveLocale('system', tag), DiveLocale.en, reason: '$tag');
    }
    // Unknown values behave like the default (follow system).
    expect(resolveLocale('fr', 'zh-CN'), DiveLocale.zhCn);
    expect(resolveLocale('fr', 'en-US'), DiveLocale.en);
  });

  test('normalizeLocale accepts only supported values', () {
    expect(normalizeLocale('zh-CN'), DiveLocale.zhCn);
    expect(normalizeLocale('zh_CN'), DiveLocale.zhCn);
    expect(normalizeLocale('en-US'), DiveLocale.en);
    expect(normalizeLocale('fr-FR'), isNull);
    expect(normalizeLocale(null), isNull);
    expect(normalizeLocale(123), isNull);
  });

  test('translate interpolates params and falls back to English', () {
    expect(translate(DiveLocale.en, 'common.close'), 'Close');
    expect(translate(DiveLocale.zhCn, 'common.close'), '关闭');
    expect(translate(DiveLocale.zhCn, 'status.connectedPid', {'pid': 42}), '已连接 · PID 42');
    expect(interpolate('Hello {name} {missing}', {'name': 'Dive'}), 'Hello Dive {missing}');
    expect(translate(DiveLocale.en, 'missing.key'), 'missing.key');
  });

  test('times follow the locale like toLocaleTimeString', () {
    final value = DateTime(2026, 12, 17, 20, 34, 56);
    expect(formatTime(value, DiveLocale.en), '8:34:56 PM');
    expect(formatTime(value, DiveLocale.zhCn), '20:34:56');
    expect(formatTime(value, DiveLocale.it), '20:34:56');
    expect(formatTime(value, DiveLocale.en, seconds: false), '08:34 PM');
    expect(formatTime(DateTime(2026, 1, 1, 0, 5), DiveLocale.en, seconds: false), '12:05 AM');
    expect(formatDateTime(value, DiveLocale.en), 'Dec 17, 08:34 PM');
    expect(formatDateTime(value, DiveLocale.zhCn), '12月17日 20:34');
    expect(formatDateTime(value, DiveLocale.it), '17 dic, 20:34');
  });

  test('tool-call descriptions are localized while tool names stay untouched', () {
    const click = {'x': 100, 'y': 200};
    expect(describeToolCall('click', click, active: false), 'Clicked');
    expect(describeToolCall('click', click, active: false, locale: DiveLocale.zhCn), '已点击');
    expect(describeApprovalAction('click', click), 'Click');
    expect(describeApprovalAction('click', click, DiveLocale.zhCn), '点击');
    expect(describePlannedTool('click', click), 'Would click');
    expect(describePlannedTool('click', click, DiveLocale.zhCn), '将点击');

    final progress = buildRunProgress(
      [
        RunEventRecord(const RunEvent({
          'type': 'tool_call',
          'toolCallId': 'call-1',
          'name': 'click',
          'input': click,
          'timestamp': '2026-12-17T12:00:00Z',
        })),
      ],
      prompt: 'open settings',
      locale: DiveLocale.zhCn,
    );
    expect(progress.steps.first.toolName, 'click');
    expect(progress.steps.first.title, '已点击');
    expect(progress.currentStep?.activeTitle, '正在点击…');
  });

  group('resolveLocale', () {
    test('fixed settings win over the OS language', () {
      expect(resolveLocale('en', 'it-IT'), DiveLocale.en);
      expect(resolveLocale('zh-CN', 'it-IT'), DiveLocale.zhCn);
      expect(resolveLocale('it', 'zh-CN'), DiveLocale.it);
    });

    test('system follows Chinese and Italian OS locales, English otherwise', () {
      expect(resolveLocale('system', 'zh_CN'), DiveLocale.zhCn);
      expect(resolveLocale('system', 'it_IT'), DiveLocale.it);
      expect(resolveLocale('system', 'it-CH'), DiveLocale.it);
      expect(resolveLocale('system', 'it'), DiveLocale.it);
      expect(resolveLocale('system', 'de-DE'), DiveLocale.en);
      expect(resolveLocale(null, ''), DiveLocale.en);
    });

    test('normalizeLocale accepts Italian tags', () {
      expect(normalizeLocale('it'), DiveLocale.it);
      expect(normalizeLocale('it-IT'), DiveLocale.it);
      expect(normalizeLocale('fr'), isNull);
      expect(isLanguageSetting('it'), isTrue);
    });
  });

  test('every locale has every English key with the same placeholders', () {
    final english = messages[DiveLocale.en]!;
    for (final locale in DiveLocale.values) {
      final catalog = messages[locale]!;
      final missing = english.keys.where((key) => !catalog.containsKey(key)).toList();
      expect(missing, isEmpty, reason: '${locale.code} is missing keys');
      for (final entry in english.entries) {
        expect(
          _placeholders(catalog[entry.key]!),
          _placeholders(entry.value),
          reason: '${locale.code} ${entry.key}',
        );
      }
      final extra = catalog.keys.where((key) => !english.containsKey(key)).toList();
      expect(extra, isEmpty, reason: '${locale.code} has keys English lacks');
    }
  });

  test('Italian translates and formats dates', () {
    expect(translate(DiveLocale.it, 'common.cancel'), 'Annulla');
    expect(translate(DiveLocale.it, 'settings.about.languageIt'), 'Italiano');
    final date = DateTime(2026, 3, 4, 14, 5);
    expect(formatMonthDay(date, DiveLocale.it), '4 mar');
    expect(formatDateTime(date, DiveLocale.it), '4 mar, 14:05');
    expect(formatTime(date, DiveLocale.it), '14:05:00');
  });
}
