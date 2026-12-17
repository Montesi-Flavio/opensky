import test from 'node:test';
import assert from 'node:assert/strict';
import {
  en,
  zhCN,
  formatDateTime,
  formatTime,
  interpolate,
  localeArgValue,
  localeFromArgv,
  normalizeLocale,
  resolveLocale,
  translate,
  type Locale,
  type MessageKey,
} from '../src/shared/i18n';
import {
  buildRunProgress,
  describeApprovalAction,
  describePlannedTool,
  describeToolCall,
} from '../src/shared/runModel';

function placeholders(template: string): string[] {
  return [...template.matchAll(/\{(\w+)\}/g)].map((match) => match[1]).sort();
}

test('en and zh-CN message catalogs have identical keys and non-empty values', () => {
  const enKeys = Object.keys(en).sort();
  const zhKeys = Object.keys(zhCN).sort();
  assert.deepEqual(zhKeys, enKeys);
  for (const key of enKeys as MessageKey[]) {
    assert.ok(en[key].trim().length > 0, `empty en message for ${key}`);
    assert.ok(zhCN[key].trim().length > 0, `empty zh-CN message for ${key}`);
  }
});

test('en and zh-CN messages use the same placeholder names', () => {
  for (const key of Object.keys(en) as MessageKey[]) {
    assert.deepEqual(
      placeholders(zhCN[key]),
      placeholders(en[key]),
      `placeholder mismatch for ${key}`,
    );
  }
});

test('resolveLocale maps system Chinese locales to zh-CN and everything else to en', () => {
  assert.equal(resolveLocale('system', 'zh-CN'), 'zh-CN');
  assert.equal(resolveLocale('system', 'zh_CN'), 'zh-CN');
  assert.equal(resolveLocale('system', 'zh-TW'), 'zh-CN');
  assert.equal(resolveLocale('system', 'zh-Hans-CN'), 'zh-CN');
  assert.equal(resolveLocale('system', 'zh'), 'zh-CN');
  assert.equal(resolveLocale('system', 'ZH-cn'), 'zh-CN');
  assert.equal(resolveLocale('system', 'en-US'), 'en');
  assert.equal(resolveLocale('system', 'fr-FR'), 'en');
  assert.equal(resolveLocale('system', ''), 'en');
  assert.equal(resolveLocale('system', undefined), 'en');
  assert.equal(resolveLocale('system', null), 'en');
});

test('explicit language setting overrides the system locale', () => {
  assert.equal(resolveLocale('en', 'zh-CN'), 'en');
  assert.equal(resolveLocale('zh-CN', 'en-US'), 'zh-CN');
  assert.equal(resolveLocale('system', 'zh-CN'), 'zh-CN');
  // Unknown values behave like the default (follow system).
  assert.equal(resolveLocale('fr' as string, 'zh-CN'), 'zh-CN');
  assert.equal(resolveLocale('fr' as string, 'en-US'), 'en');
});

test('locale helpers normalize only supported values', () => {
  assert.equal(normalizeLocale('zh-CN'), 'zh-CN');
  assert.equal(normalizeLocale('zh_CN'), 'zh-CN');
  assert.equal(normalizeLocale('en-US'), 'en');
  assert.equal(normalizeLocale('fr-FR'), null);
  assert.equal(normalizeLocale(undefined), null);
  assert.equal(normalizeLocale(123), null);

  const arg = localeArgValue('zh-CN');
  assert.equal(localeFromArgv(['electron', arg, '--other']), 'zh-CN');
  assert.equal(localeFromArgv(['electron', localeArgValue('en')]), 'en');
  assert.equal(localeFromArgv(['electron']), null);
});

test('translate interpolates params and falls back to English', () => {
  assert.equal(translate('en', 'common.close'), 'Close');
  assert.equal(translate('zh-CN', 'common.close'), '关闭');
  assert.equal(
    translate('zh-CN', 'status.connectedPid', { pid: 42 }),
    '已连接 · PID 42',
  );
  assert.equal(interpolate('Hello {name} {missing}', { name: 'Dive' }), 'Hello Dive {missing}');
  assert.equal(translate('en', 'missing.key' as MessageKey), 'missing.key');
});

test('date and time formatting follows the selected locale', () => {
  const value = new Date('2026-12-17T12:34:56Z');
  for (const locale of ['en', 'zh-CN'] as Locale[]) {
    const time = formatTime(value, locale);
    const dateTime = formatDateTime(value, locale);
    assert.equal(time, value.toLocaleTimeString(locale));
    assert.equal(
      dateTime,
      value.toLocaleString(locale, {
        month: 'short',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
      }),
    );
    assert.notEqual(time, '—');
    assert.ok(dateTime.length > 0);
  }
});

test('tool-call descriptions are localized while tool names stay untouched', () => {
  const click = { x: 100, y: 200 };
  assert.equal(describeToolCall('click', click, 'past'), 'Clicked');
  assert.equal(describeToolCall('click', click, 'past', 'zh-CN'), '已点击');
  assert.equal(describeApprovalAction('click', click, 'en'), 'Click');
  assert.equal(describeApprovalAction('click', click, 'zh-CN'), '点击');
  assert.equal(describePlannedTool('click', click, 'en'), 'Would click');
  assert.equal(describePlannedTool('click', click, 'zh-CN'), '将点击');

  const progress = buildRunProgress(
    [
      {
        event: {
          type: 'tool_call',
          toolCallId: 'call-1',
          name: 'click',
          input: click,
          timestamp: '2026-12-17T12:00:00Z',
        },
      },
    ],
    'open settings',
    'zh-CN',
  );
  assert.equal(progress.steps[0].toolName, 'click');
  assert.equal(progress.steps[0].title, '已点击');
  assert.equal(progress.currentStep?.activeTitle, '正在点击…');
});
