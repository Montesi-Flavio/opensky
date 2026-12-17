import test from 'node:test';
import assert from 'node:assert/strict';
import {
  cleanErrorMessage,
  localizeErrorMessage,
  localizeLiveEventError,
  localizeSidecarMessage,
  localizeSidecarRpcError,
  localizeStatusMessage,
} from '../src/shared/i18n/errors';

test('status messages are localized and fall back to the raw text', () => {
  assert.equal(localizeStatusMessage('starting sidecar…', 'en'), 'starting sidecar…');
  assert.equal(localizeStatusMessage('starting sidecar…', 'zh-CN'), '正在启动 Sidecar…');
  assert.equal(
    localizeStatusMessage('failed to start sidecar: ENOENT', 'zh-CN'),
    '启动 Sidecar 失败：ENOENT',
  );
  assert.equal(
    localizeStatusMessage('sidecar exited (code=1, signal=null)', 'zh-CN'),
    'Sidecar 已退出（退出码 1，信号 null）',
  );
  assert.equal(
    localizeStatusMessage('sidecar error: boom', 'zh-CN'),
    'Sidecar 错误：boom',
  );
  assert.equal(localizeStatusMessage('', 'zh-CN'), 'Sidecar 已断开');
  assert.equal(localizeStatusMessage('custom status', 'zh-CN'), 'custom status');
});

test('common sidecar errors map to localized messages', () => {
  assert.equal(
    localizeSidecarMessage('a realtime session is already active', 'zh-CN'),
    '已有实时会话在进行中',
  );
  assert.equal(
    localizeSidecarMessage('a realtime session is already active', 'en'),
    'a realtime session is already active',
  );
  assert.equal(localizeSidecarMessage('invalid params', 'zh-CN'), '请求参数无效');
  assert.equal(
    localizeSidecarMessage('approval request "req-1" not found', 'zh-CN'),
    '找不到审批请求“req-1”',
  );
  assert.equal(
    localizeSidecarMessage('live: invalid configuration: unknown provider "foo"', 'zh-CN'),
    '未知的实时模型提供商：foo',
  );
  assert.equal(
    localizeSidecarMessage('live: invalid configuration: qwen api key is required', 'zh-CN'),
    'Qwen-Omni-Realtime 需要 API key',
  );
  assert.equal(
    localizeSidecarMessage('something unexpected happened', 'zh-CN'),
    'something unexpected happened',
  );
  assert.equal(
    localizeSidecarMessage('review mode: confirm side-effect action', 'zh-CN'),
    '审查模式：请确认副作用操作',
  );
  assert.equal(
    localizeSidecarMessage('action limit reached (12)', 'zh-CN'),
    '已达到操作次数上限（12）',
  );
  assert.equal(
    localizeSidecarMessage('review mode: confirm side-effect action', 'en'),
    'review mode: confirm side-effect action',
  );
});

test('RPC errors prefer message mapping, then application/RPC codes', () => {
  assert.equal(
    localizeSidecarRpcError('zh-CN', {
      rpcCode: -32008,
      appCode: 'live_busy',
      message: 'something opaque',
    }),
    '已有实时会话在进行中',
  );
  assert.equal(
    localizeSidecarRpcError('zh-CN', {
      rpcCode: -32009,
      message: 'opaque',
    }),
    '找不到实时会话',
  );
  assert.equal(
    localizeSidecarRpcError('zh-CN', {
      rpcCode: -32003,
      appCode: 'approval_not_found',
      message: 'approval request "x" not found',
    }),
    '找不到审批请求“x”',
  );
  assert.equal(
    localizeSidecarRpcError('zh-CN', { message: 'plain error', detail: 'detail' }),
    'plain error: detail',
  );
});

test('live event error codes map to localized category messages', () => {
  assert.equal(
    localizeLiveEventError('auth', 'qwen unauthorized', 'zh-CN'),
    '身份验证失败，请检查 API key。',
  );
  assert.equal(
    localizeLiveEventError('quota', undefined, 'zh-CN'),
    '额度或速率限制已用尽，请稍后重试。',
  );
  assert.equal(
    localizeLiveEventError('network', undefined, 'en'),
    'Network connection failed. Check your network and try again.',
  );
  assert.equal(
    localizeLiveEventError('media', 'screen capture unavailable: no display', 'zh-CN'),
    '屏幕捕获不可用：no display',
  );
  assert.equal(
    localizeLiveEventError('tool', 'tool execution is not configured', 'zh-CN'),
    '尚未配置工具执行。',
  );
  assert.equal(
    localizeLiveEventError('unknown', 'raw provider detail', 'zh-CN'),
    'raw provider detail',
  );
  assert.equal(
    localizeLiveEventError(undefined, undefined, 'zh-CN'),
    '实时会话失败',
  );
});

test('error wrappers from Electron IPC are stripped and localized', () => {
  assert.equal(
    cleanErrorMessage(
      new Error("Error invoking remote method 'dive:runs-get': Error: run not found"),
    ),
    'run not found',
  );
  assert.equal(
    localizeErrorMessage(
      new Error("Error invoking remote method 'dive:settings-save': Error: Cannot change settings while a realtime session is active"),
      'zh-CN',
    ),
    '实时会话进行中，无法更改设置',
  );
  assert.equal(
    localizeErrorMessage(new Error('OS secure storage is not available on this system'), 'zh-CN'),
    '此系统无法使用操作系统安全存储',
  );
  assert.equal(localizeErrorMessage(new Error(''), 'zh-CN'), '');
});
