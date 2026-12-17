import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/i18n/errors.dart';
import 'package:icode_dive_desktop/src/i18n/i18n.dart';

// Port of desktop/tests/errors.test.ts.

const _en = DiveLocale.en;
const _zh = DiveLocale.zhCn;

void main() {
  test('status messages are localized and fall back to the raw text', () {
    expect(localizeStatusMessage('starting sidecar…', _en), 'starting sidecar…');
    expect(localizeStatusMessage('starting sidecar…', _zh), '正在启动 Sidecar…');
    expect(localizeStatusMessage('failed to start sidecar: ENOENT', _zh), '启动 Sidecar 失败：ENOENT');
    expect(
      localizeStatusMessage('sidecar exited (code=1, signal=null)', _zh),
      'Sidecar 已退出（退出码 1，信号 null）',
    );
    expect(localizeStatusMessage('sidecar error: boom', _zh), 'Sidecar 错误：boom');
    expect(localizeStatusMessage('', _zh), 'Sidecar 已断开');
    expect(localizeStatusMessage('custom status', _zh), 'custom status');
  });

  test('common sidecar errors map to localized messages', () {
    expect(localizeSidecarMessage('a realtime session is already active', _zh), '已有实时会话在进行中');
    expect(
      localizeSidecarMessage('a realtime session is already active', _en),
      'a realtime session is already active',
    );
    expect(localizeSidecarMessage('invalid params', _zh), '请求参数无效');
    expect(localizeSidecarMessage('approval request "req-1" not found', _zh), '找不到审批请求“req-1”');
    expect(
      localizeSidecarMessage('live: invalid configuration: unknown provider "foo"', _zh),
      '未知的实时模型提供商：foo',
    );
    expect(
      localizeSidecarMessage('live: invalid configuration: qwen api key is required', _zh),
      'Qwen-Omni-Realtime 需要 API key',
    );
    expect(localizeSidecarMessage('something unexpected happened', _zh), 'something unexpected happened');
    expect(localizeSidecarMessage('review mode: confirm side-effect action', _zh), '审查模式：请确认副作用操作');
    expect(localizeSidecarMessage('action limit reached (12)', _zh), '已达到操作次数上限（12）');
    expect(
      localizeSidecarMessage('review mode: confirm side-effect action', _en),
      'review mode: confirm side-effect action',
    );
  });

  test('RPC errors prefer message mapping, then application/RPC codes', () {
    expect(
      localizeSidecarRpcError(
        _zh,
        const RpcErrorInfo(rpcCode: -32008, appCode: 'live_busy', message: 'something opaque'),
      ),
      '已有实时会话在进行中',
    );
    expect(localizeSidecarRpcError(_zh, const RpcErrorInfo(rpcCode: -32009, message: 'opaque')), '找不到实时会话');
    expect(
      localizeSidecarRpcError(
        _zh,
        const RpcErrorInfo(rpcCode: -32003, appCode: 'approval_not_found', message: 'approval request "x" not found'),
      ),
      '找不到审批请求“x”',
    );
    expect(
      localizeSidecarRpcError(_zh, const RpcErrorInfo(message: 'plain error', detail: 'detail')),
      'plain error: detail',
    );
  });

  test('live event error codes map to localized category messages', () {
    expect(localizeLiveEventError('auth', 'qwen unauthorized', _zh), '身份验证失败，请检查 API key。');
    expect(localizeLiveEventError('quota', null, _zh), '额度或速率限制已用尽，请稍后重试。');
    expect(
      localizeLiveEventError('network', null, _en),
      'Network connection failed. Check your network and try again.',
    );
    expect(
      localizeLiveEventError('media', 'screen capture unavailable: no display', _zh),
      '屏幕捕获不可用：no display',
    );
    expect(localizeLiveEventError('tool', 'tool execution is not configured', _zh), '尚未配置工具执行。');
    expect(localizeLiveEventError('unknown', 'raw provider detail', _zh), 'raw provider detail');
    expect(localizeLiveEventError(null, null, _zh), '实时会话失败');
  });

  test('exception prefixes are stripped and the message localized', () {
    // Electron strips its IPC wrapper; in Flutter the wrapper is Dart's prefix.
    expect(cleanErrorMessage(Exception('run not found')), 'run not found');
    expect(cleanErrorMessage(StateError('run not found')), 'run not found');
    expect(
      localizeErrorMessage(Exception('Cannot change settings while a realtime session is active'), _zh),
      '实时会话进行中，无法更改设置',
    );
    expect(
      localizeErrorMessage(Exception('OS secure storage is not available on this system'), _zh),
      '此系统无法使用操作系统安全存储',
    );
    expect(localizeErrorMessage(Exception(''), _zh), '');
  });

  test('Italian uses the same mappings', () {
    expect(localizeStatusMessage('', DiveLocale.it), translate(DiveLocale.it, 'status.sidecarDisconnected'));
    expect(
      localizeSidecarMessage('a realtime session is already active', DiveLocale.it),
      isNot('a realtime session is already active'),
    );
    expect(localizeSidecarMessage('something unexpected happened', DiveLocale.it), 'something unexpected happened');
  });
}
