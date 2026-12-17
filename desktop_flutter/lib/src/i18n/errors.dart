import 'i18n.dart';

// Port of desktop/src/shared/i18n/errors.ts: maps the sidecar's and the
// shell's English error texts (and JSON-RPC error codes) to catalog messages.

/// A JSON-RPC error from the sidecar (`error.code`, `error.data.code`,
/// `error.message`, `error.data.detail`).
class RpcErrorInfo {
  const RpcErrorInfo({required this.message, this.rpcCode, this.appCode, this.detail});

  final int? rpcCode;
  final String? appCode;
  final String message;
  final String? detail;
}

/// The message of an exception without Dart's `Exception: ` / `Error: ` prefix.
String cleanErrorMessage(Object? error) {
  final raw = error?.toString() ?? '';
  return raw.replaceFirst(RegExp(r'^(Exception|Error|Bad state|Invalid argument\(s\)): '), '').trim();
}

String? _localizeKnownStatusMessage(String raw, DiveLocale locale) {
  final value = raw.trim();
  if (value.isEmpty) return null;
  String t(String key, [MessageParams? params]) => translate(locale, key, params);
  switch (value) {
    case 'starting sidecar…' || 'starting sidecar...':
      return t('status.startingSidecar');
    case 'restarting sidecar…' || 'restarting sidecar...':
      return t('status.restartingSidecar');
    case 'sidecar disconnected':
      return t('status.sidecarDisconnected');
    case 'sidecar unavailable':
      return t('status.sidecarUnavailable');
    case 'sidecar is not running':
      return t('status.sidecarNotRunning');
    case 'sidecar is not available':
      return t('status.sidecarNotAvailable');
    case 'sidecar did not become ready':
      return t('status.sidecarDidNotBecomeReady');
    case 'sidecar RPC error':
      return t('errors.sidecar.rpcError');
  }
  final failedStart = RegExp(r'^failed to start sidecar:\s*(.*)$', caseSensitive: false, dotAll: true)
      .firstMatch(value);
  if (failedStart != null) {
    return t('status.failedToStartSidecar', {'detail': failedStart.group(1)!.trim()});
  }
  final sidecarError =
      RegExp(r'^sidecar error:\s*(.*)$', caseSensitive: false, dotAll: true).firstMatch(value);
  if (sidecarError != null) {
    return t('status.sidecarError', {'detail': sidecarError.group(1)!.trim()});
  }
  final exited =
      RegExp(r'^sidecar exited \(code=([^,]+),\s*signal=([^)]+)\)$', caseSensitive: false).firstMatch(value);
  if (exited != null) {
    return t('status.sidecarExited', {'code': exited.group(1)!.trim(), 'signal': exited.group(2)!.trim()});
  }
  final notReady = RegExp(r'^sidecar did not become ready:\s*(.*)$', caseSensitive: false, dotAll: true)
      .firstMatch(value);
  if (notReady != null) {
    return t('status.sidecarDidNotBecomeReadyDetail', {'detail': notReady.group(1)!.trim()});
  }
  return null;
}

/// A sidecar status line in [locale]; an empty one means "disconnected".
String localizeStatusMessage(String? message, DiveLocale locale) {
  if (message == null || message.trim().isEmpty) {
    return translate(locale, 'status.sidecarDisconnected');
  }
  return _localizeKnownStatusMessage(message, locale) ?? message;
}

const _exactKeys = {
  'invalid params': 'errors.sidecar.invalidParams',
  'realtime session is unavailable': 'errors.sidecar.liveUnavailable',
  'realtime session not found': 'errors.sidecar.liveNotFound',
  'a realtime session is already active': 'errors.sidecar.liveBusy',
  'live: a session is already active': 'errors.sidecar.liveBusy',
  'approval request not found': 'errors.sidecar.approvalNotFound',
  'run not found': 'errors.sidecar.runNotFound',
  'run metadata is unreadable': 'errors.sidecar.runUnreadable',
  'requestId is required': 'main.error.requestIdRequired',
  'invalid runId': 'main.error.invalidRunId',
  'windowId is required': 'errors.sidecar.windowIdRequired',
  'sessionId is required': 'errors.sidecar.sessionIdRequired',
  'pcm must be base64': 'errors.sidecar.pcmMustBeBase64',
  'allow is required': 'errors.sidecar.allowRequired',
  'internal error': 'errors.sidecar.internal',
  'Cannot change settings while a realtime session is active': 'main.error.settingsWhileLive',
  'Run folder not found': 'main.error.runFolderNotFound',
  'invalid url': 'main.error.invalidUrl',
  'url is not allowed': 'main.error.urlNotAllowed',
  'invalid text': 'main.error.invalidText',
  'secure storage is not initialized': 'main.error.secureStorageNotInitialized',
  'live.start requires a provider': 'main.error.liveProviderRequired',
  'invalid live.audio parameters': 'main.error.invalidLiveAudio',
  'live audio frame is too large': 'main.error.liveAudioTooLarge',
  'live.text requires sessionId and text': 'main.error.liveTextRequired',
  'live.interrupt requires sessionId': 'main.error.liveSessionIdRequired',
  'API key must not be empty': 'errors.secrets.apiKeyEmpty',
  'API key is too long': 'errors.secrets.apiKeyTooLong',
  'OS secure storage is not available on this system': 'errors.secrets.storageUnavailable',
  'review mode: confirm side-effect action': 'reasons.reviewMode',
  'dry-run: side-effect actions are disabled': 'reasons.dryRun',
  'sensitive action: Win key requires confirmation': 'reasons.winKey',
  'sensitive action: Alt+F4 requires confirmation': 'reasons.altF4',
  'sensitive action: Ctrl+Shift+Esc requires confirmation': 'reasons.ctrlShiftEsc',
  'unknown policy mode': 'reasons.unknownPolicy',
  'approval timed out': 'reasons.approvalTimedOut',
  'user denied the action': 'reasons.userDenied',
  'approval required but no approval handler is configured': 'reasons.noApprovalHandler',
};

/// Substring matches, checked in order.
const _containsKeys = [
  ('provider is required', 'errors.sidecar.providerRequired'),
];

const _containsKeysLate = [
  ('pcm is empty', 'errors.sidecar.pcmEmpty'),
  ('pcm must contain complete int16 samples', 'errors.sidecar.pcmInvalid'),
  ('qwen api key is required', 'errors.sidecar.qwenApiKeyRequired'),
];

String? _localizeKnownSidecarMessage(String raw, DiveLocale locale) {
  final value = raw.trim();
  if (value.isEmpty) return null;
  String t(String key, [MessageParams? params]) => translate(locale, key, params);

  final status = _localizeKnownStatusMessage(value, locale);
  if (status != null) return status;

  final exact = _exactKeys[value];
  if (exact != null) return t(exact);

  RegExpMatch? match(String pattern) => RegExp(pattern, caseSensitive: false).firstMatch(value);

  final actionLimit = match(r'^action limit reached \((\d+)\)$');
  if (actionLimit != null) return t('reasons.actionLimit', {'count': actionLimit.group(1)!});

  final approvalNotFound = match(r'^approval request "(.+)" not found$');
  if (approvalNotFound != null) {
    return t('errors.sidecar.approvalNotFoundId', {'id': approvalNotFound.group(1)!});
  }

  for (final (needle, key) in _containsKeys) {
    if (value.contains(needle)) return t(key);
  }
  final unknownProvider = match(r'unknown provider "([^"]+)"');
  if (unknownProvider != null) {
    return t('errors.sidecar.unknownProvider', {'provider': unknownProvider.group(1)!});
  }
  final noModels = match(r'provider "([^"]+)" has no models');
  if (noModels != null) return t('errors.sidecar.providerNoModels', {'provider': noModels.group(1)!});
  for (final (needle, key) in _containsKeysLate) {
    if (value.contains(needle)) return t(key);
  }
  final qwenModel = match(r'invalid qwen model "([^"]+)"');
  if (qwenModel != null) return t('errors.sidecar.invalidQwenModel', {'model': qwenModel.group(1)!});
  if (value.contains('qwen workspaceId is required')) return t('errors.sidecar.qwenWorkspaceRequired');
  if (value.contains('invalid qwen workspaceId')) return t('errors.sidecar.qwenWorkspaceInvalid');
  if (value.contains('invalid qwen websocket base URL')) return t('errors.sidecar.qwenBaseUrlInvalid');
  final qwenRegion = match(r'unsupported qwen region "([^"]+)"');
  if (qwenRegion != null) {
    return t('errors.sidecar.unsupportedQwenRegion', {'region': qwenRegion.group(1)!});
  }
  if (value.contains('gemini api key is required')) return t('errors.sidecar.geminiApiKeyRequired');
  final geminiModel = match(r'invalid gemini model "([^"]+)"');
  if (geminiModel != null) {
    return t('errors.sidecar.invalidGeminiModel', {'model': geminiModel.group(1)!});
  }
  if (value.contains('invalid gemini websocket base URL')) return t('errors.sidecar.geminiBaseUrlInvalid');
  if (value.contains('qwen expects 16 kHz PCM input')) return t('errors.sidecar.qwenPcmRate');
  if (value.contains('gemini live expects 16 kHz PCM input')) return t('errors.sidecar.geminiPcmRate');
  if (value.contains('invalid pcm frame')) return t('errors.sidecar.invalidPcmFrame');
  if (value.contains('empty image frame')) return t('errors.sidecar.emptyImageFrame');
  if (value.contains('qwen image frame exceeds the 256KB base64 limit')) {
    return t('errors.sidecar.qwenImageTooLarge');
  }
  if (value.contains('text is required')) return t('errors.sidecar.textRequired');
  final noBridge = match(r'no automatic desktop bridge for (\S+)');
  if (noBridge != null) return t('errors.sidecar.noBridge', {'platform': noBridge.group(1)!});
  final unknownBridge = match(r'unknown bridge "([^"]+)"');
  if (unknownBridge != null) return t('errors.sidecar.unknownBridge', {'name': unknownBridge.group(1)!});
  return null;
}

/// A sidecar or shell error text in [locale]; unknown texts pass through.
String localizeSidecarMessage(String raw, DiveLocale locale) =>
    _localizeKnownSidecarMessage(raw, locale) ?? raw;

const _appCodeKeys = {
  'invalid_params': 'errors.sidecar.invalidParams',
  'approval_not_found': 'errors.sidecar.approvalNotFound',
  'live_busy': 'errors.sidecar.liveBusy',
  'live_not_found': 'errors.sidecar.liveNotFound',
  'run_not_found': 'errors.sidecar.runNotFound',
};

const _rpcCodeKeys = {
  -32700: 'errors.sidecar.parseError',
  -32600: 'errors.sidecar.invalidRequest',
  -32601: 'errors.sidecar.methodNotFound',
  -32602: 'errors.sidecar.invalidParams',
  -32603: 'errors.sidecar.internal',
  -32003: 'errors.sidecar.approvalNotFound',
  -32006: 'errors.sidecar.runNotFound',
  -32008: 'errors.sidecar.liveBusy',
  -32009: 'errors.sidecar.liveNotFound',
};

String localizeSidecarRpcError(DiveLocale locale, RpcErrorInfo info) {
  final byMessage = _localizeKnownSidecarMessage(info.message, locale);
  if (byMessage != null) return byMessage;
  final appKey = _appCodeKeys[info.appCode];
  if (appKey != null) return translate(locale, appKey);
  final rpcKey = _rpcCodeKeys[info.rpcCode];
  if (rpcKey != null) return translate(locale, rpcKey);
  final detail = info.detail;
  if (detail != null && detail.isNotEmpty) return '${info.message}: $detail';
  return info.message.isNotEmpty ? info.message : translate(locale, 'errors.sidecar.rpcError');
}

const _liveErrorKeys = {
  'auth': 'errors.live.auth',
  'quota': 'errors.live.quota',
  'network': 'errors.live.network',
  'timeout': 'errors.live.timeout',
  'media': 'errors.live.media',
  'tool': 'errors.live.tool',
  'connect': 'errors.live.connect',
  'protocol': 'errors.live.protocol',
  'internal': 'errors.live.internal',
};

/// The text for a `live.event` of type `error` (its `code` and `message`).
String localizeLiveEventError(String? code, String? message, DiveLocale locale) {
  final detail = (message ?? '').trim();
  final capture = RegExp(r'screen capture unavailable:\s*(.*)', caseSensitive: false).firstMatch(detail);
  if (capture != null) {
    return translate(locale, 'errors.live.screenCaptureUnavailable', {'detail': capture.group(1)!.trim()});
  }
  if (detail == 'tool execution is not configured' || detail == 'tool bridge is not configured') {
    return translate(locale, 'errors.live.toolNotConfigured');
  }
  final enqueue = RegExp(r'enqueue tool call:\s*(.*)', caseSensitive: false).firstMatch(detail);
  if (enqueue != null) {
    return translate(locale, 'errors.live.toolEnqueueFailed', {'detail': enqueue.group(1)!.trim()});
  }
  final key = _liveErrorKeys[code];
  if (key != null) return translate(locale, key);
  if (detail.isNotEmpty) return localizeSidecarMessage(detail, locale);
  return translate(locale, 'errors.live.sessionFailed');
}

/// [error]'s message, cleaned and localized.
String localizeErrorMessage(Object? error, DiveLocale locale) {
  final cleaned = cleanErrorMessage(error);
  return cleaned.isEmpty ? '' : localizeSidecarMessage(cleaned, locale);
}
