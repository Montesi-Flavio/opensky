import { translate, type Locale, type MessageKey, type MessageParams } from './index';

export interface RpcErrorInfo {
  rpcCode?: number;
  appCode?: string;
  message: string;
  detail?: string;
}

export function cleanErrorMessage(error: unknown): string {
  const raw = error instanceof Error ? error.message : String(error ?? '');
  return raw
    .replace(/^Error invoking remote method '[^']+': Error: /, '')
    .replace(/^Error: /, '')
    .trim();
}

function t(locale: Locale, key: MessageKey, params?: MessageParams): string {
  return translate(locale, key, params);
}

function localizeKnownStatusMessage(raw: string, locale: Locale): string | null {
  const value = raw.trim();
  if (!value) {
    return null;
  }
  if (value === 'starting sidecar…' || value === 'starting sidecar...') {
    return t(locale, 'status.startingSidecar');
  }
  if (value === 'restarting sidecar…' || value === 'restarting sidecar...') {
    return t(locale, 'status.restartingSidecar');
  }
  if (value === 'sidecar disconnected') {
    return t(locale, 'status.sidecarDisconnected');
  }
  if (value === 'sidecar unavailable') {
    return t(locale, 'status.sidecarUnavailable');
  }
  if (value === 'sidecar is not running') {
    return t(locale, 'status.sidecarNotRunning');
  }
  if (value === 'sidecar is not available') {
    return t(locale, 'status.sidecarNotAvailable');
  }
  if (value === 'sidecar did not become ready') {
    return t(locale, 'status.sidecarDidNotBecomeReady');
  }
  if (value === 'sidecar RPC error') {
    return t(locale, 'errors.sidecar.rpcError');
  }
  const failedStart = value.match(/^failed to start sidecar:\s*(.*)$/is);
  if (failedStart) {
    return t(locale, 'status.failedToStartSidecar', { detail: failedStart[1].trim() });
  }
  const sidecarError = value.match(/^sidecar error:\s*(.*)$/is);
  if (sidecarError) {
    return t(locale, 'status.sidecarError', { detail: sidecarError[1].trim() });
  }
  const exited = value.match(/^sidecar exited \(code=([^,]+),\s*signal=([^)]+)\)$/i);
  if (exited) {
    return t(locale, 'status.sidecarExited', {
      code: exited[1].trim(),
      signal: exited[2].trim(),
    });
  }
  const notReady = value.match(/^sidecar did not become ready:\s*(.*)$/is);
  if (notReady) {
    return t(locale, 'status.sidecarDidNotBecomeReadyDetail', {
      detail: notReady[1].trim(),
    });
  }
  return null;
}

export function localizeStatusMessage(
  message: string | undefined | null,
  locale: Locale,
): string {
  if (!message || !message.trim()) {
    return t(locale, 'status.sidecarDisconnected');
  }
  return localizeKnownStatusMessage(message, locale) ?? message;
}

function localizeKnownSidecarMessage(raw: string, locale: Locale): string | null {
  const value = raw.trim();
  if (!value) {
    return null;
  }
  const status = localizeKnownStatusMessage(value, locale);
  if (status) {
    return status;
  }

  switch (value) {
    case 'invalid params':
      return t(locale, 'errors.sidecar.invalidParams');
    case 'realtime session is unavailable':
      return t(locale, 'errors.sidecar.liveUnavailable');
    case 'realtime session not found':
      return t(locale, 'errors.sidecar.liveNotFound');
    case 'a realtime session is already active':
    case 'live: a session is already active':
      return t(locale, 'errors.sidecar.liveBusy');
    case 'approval request not found':
      return t(locale, 'errors.sidecar.approvalNotFound');
    case 'run not found':
      return t(locale, 'errors.sidecar.runNotFound');
    case 'run metadata is unreadable':
      return t(locale, 'errors.sidecar.runUnreadable');
    case 'requestId is required':
      return t(locale, 'main.error.requestIdRequired');
    case 'invalid runId':
      return t(locale, 'main.error.invalidRunId');
    case 'windowId is required':
      return t(locale, 'errors.sidecar.windowIdRequired');
    case 'sessionId is required':
      return t(locale, 'errors.sidecar.sessionIdRequired');
    case 'pcm must be base64':
      return t(locale, 'errors.sidecar.pcmMustBeBase64');
    case 'allow is required':
      return t(locale, 'errors.sidecar.allowRequired');
    case 'internal error':
      return t(locale, 'errors.sidecar.internal');
    case 'Cannot change settings while a realtime session is active':
      return t(locale, 'main.error.settingsWhileLive');
    case 'Run folder not found':
      return t(locale, 'main.error.runFolderNotFound');
    case 'invalid url':
      return t(locale, 'main.error.invalidUrl');
    case 'url is not allowed':
      return t(locale, 'main.error.urlNotAllowed');
    case 'invalid text':
      return t(locale, 'main.error.invalidText');
    case 'secure storage is not initialized':
      return t(locale, 'main.error.secureStorageNotInitialized');
    case 'live.start requires a provider':
      return t(locale, 'main.error.liveProviderRequired');
    case 'invalid live.audio parameters':
      return t(locale, 'main.error.invalidLiveAudio');
    case 'live audio frame is too large':
      return t(locale, 'main.error.liveAudioTooLarge');
    case 'live.text requires sessionId and text':
      return t(locale, 'main.error.liveTextRequired');
    case 'live.interrupt requires sessionId':
      return t(locale, 'main.error.liveSessionIdRequired');
    case 'API key must not be empty':
      return t(locale, 'errors.secrets.apiKeyEmpty');
    case 'API key is too long':
      return t(locale, 'errors.secrets.apiKeyTooLong');
    case 'OS secure storage is not available on this system':
      return t(locale, 'errors.secrets.storageUnavailable');
    case 'review mode: confirm side-effect action':
      return t(locale, 'reasons.reviewMode');
    case 'dry-run: side-effect actions are disabled':
      return t(locale, 'reasons.dryRun');
    case 'sensitive action: Win key requires confirmation':
      return t(locale, 'reasons.winKey');
    case 'sensitive action: Alt+F4 requires confirmation':
      return t(locale, 'reasons.altF4');
    case 'sensitive action: Ctrl+Shift+Esc requires confirmation':
      return t(locale, 'reasons.ctrlShiftEsc');
    case 'unknown policy mode':
      return t(locale, 'reasons.unknownPolicy');
    case 'approval timed out':
      return t(locale, 'reasons.approvalTimedOut');
    case 'user denied the action':
      return t(locale, 'reasons.userDenied');
    case 'approval required but no approval handler is configured':
      return t(locale, 'reasons.noApprovalHandler');
    default:
      break;
  }

  const actionLimit = value.match(/^action limit reached \((\d+)\)$/i);
  if (actionLimit) {
    return t(locale, 'reasons.actionLimit', { count: actionLimit[1] });
  }

  const approvalNotFound = value.match(/^approval request "(.+)" not found$/i);
  if (approvalNotFound) {
    return t(locale, 'errors.sidecar.approvalNotFoundId', { id: approvalNotFound[1] });
  }

  if (value.includes('provider is required')) {
    return t(locale, 'errors.sidecar.providerRequired');
  }
  const unknownProvider = value.match(/unknown provider "([^"]+)"/i);
  if (unknownProvider) {
    return t(locale, 'errors.sidecar.unknownProvider', { provider: unknownProvider[1] });
  }
  const noModels = value.match(/provider "([^"]+)" has no models/i);
  if (noModels) {
    return t(locale, 'errors.sidecar.providerNoModels', { provider: noModels[1] });
  }
  if (value.includes('pcm is empty')) {
    return t(locale, 'errors.sidecar.pcmEmpty');
  }
  if (value.includes('pcm must contain complete int16 samples')) {
    return t(locale, 'errors.sidecar.pcmInvalid');
  }
  if (value.includes('qwen api key is required')) {
    return t(locale, 'errors.sidecar.qwenApiKeyRequired');
  }
  const qwenModel = value.match(/invalid qwen model "([^"]+)"/i);
  if (qwenModel) {
    return t(locale, 'errors.sidecar.invalidQwenModel', { model: qwenModel[1] });
  }
  if (value.includes('qwen workspaceId is required')) {
    return t(locale, 'errors.sidecar.qwenWorkspaceRequired');
  }
  if (value.includes('invalid qwen workspaceId')) {
    return t(locale, 'errors.sidecar.qwenWorkspaceInvalid');
  }
  if (value.includes('invalid qwen websocket base URL')) {
    return t(locale, 'errors.sidecar.qwenBaseUrlInvalid');
  }
  const qwenRegion = value.match(/unsupported qwen region "([^"]+)"/i);
  if (qwenRegion) {
    return t(locale, 'errors.sidecar.unsupportedQwenRegion', { region: qwenRegion[1] });
  }
  if (value.includes('gemini api key is required')) {
    return t(locale, 'errors.sidecar.geminiApiKeyRequired');
  }
  const geminiModel = value.match(/invalid gemini model "([^"]+)"/i);
  if (geminiModel) {
    return t(locale, 'errors.sidecar.invalidGeminiModel', { model: geminiModel[1] });
  }
  if (value.includes('invalid gemini websocket base URL')) {
    return t(locale, 'errors.sidecar.geminiBaseUrlInvalid');
  }
  if (value.includes('qwen expects 16 kHz PCM input')) {
    return t(locale, 'errors.sidecar.qwenPcmRate');
  }
  if (value.includes('gemini live expects 16 kHz PCM input')) {
    return t(locale, 'errors.sidecar.geminiPcmRate');
  }
  if (value.includes('invalid pcm frame')) {
    return t(locale, 'errors.sidecar.invalidPcmFrame');
  }
  if (value.includes('empty image frame')) {
    return t(locale, 'errors.sidecar.emptyImageFrame');
  }
  if (value.includes('qwen image frame exceeds the 256KB base64 limit')) {
    return t(locale, 'errors.sidecar.qwenImageTooLarge');
  }
  if (value.includes('text is required')) {
    return t(locale, 'errors.sidecar.textRequired');
  }
  const noBridge = value.match(/no automatic desktop bridge for (\S+)/i);
  if (noBridge) {
    return t(locale, 'errors.sidecar.noBridge', { platform: noBridge[1] });
  }
  const unknownBridge = value.match(/unknown bridge "([^"]+)"/i);
  if (unknownBridge) {
    return t(locale, 'errors.sidecar.unknownBridge', { name: unknownBridge[1] });
  }
  return null;
}

export function localizeSidecarMessage(raw: string, locale: Locale): string {
  return localizeKnownSidecarMessage(raw, locale) ?? raw;
}

const APP_CODE_KEYS: Record<string, MessageKey> = {
  invalid_params: 'errors.sidecar.invalidParams',
  approval_not_found: 'errors.sidecar.approvalNotFound',
  live_busy: 'errors.sidecar.liveBusy',
  live_not_found: 'errors.sidecar.liveNotFound',
  run_not_found: 'errors.sidecar.runNotFound',
};

const RPC_CODE_KEYS: Record<number, MessageKey> = {
  [-32700]: 'errors.sidecar.parseError',
  [-32600]: 'errors.sidecar.invalidRequest',
  [-32601]: 'errors.sidecar.methodNotFound',
  [-32602]: 'errors.sidecar.invalidParams',
  [-32603]: 'errors.sidecar.internal',
  [-32003]: 'errors.sidecar.approvalNotFound',
  [-32006]: 'errors.sidecar.runNotFound',
  [-32008]: 'errors.sidecar.liveBusy',
  [-32009]: 'errors.sidecar.liveNotFound',
};

export function localizeSidecarRpcError(locale: Locale, info: RpcErrorInfo): string {
  const byMessage = localizeKnownSidecarMessage(info.message, locale);
  if (byMessage) {
    return byMessage;
  }
  if (info.appCode && APP_CODE_KEYS[info.appCode]) {
    return t(locale, APP_CODE_KEYS[info.appCode]);
  }
  if (typeof info.rpcCode === 'number' && RPC_CODE_KEYS[info.rpcCode]) {
    return t(locale, RPC_CODE_KEYS[info.rpcCode]);
  }
  if (info.detail) {
    return `${info.message}: ${info.detail}`;
  }
  return info.message || t(locale, 'errors.sidecar.rpcError');
}

const LIVE_ERROR_KEYS: Record<string, MessageKey> = {
  auth: 'errors.live.auth',
  quota: 'errors.live.quota',
  network: 'errors.live.network',
  timeout: 'errors.live.timeout',
  media: 'errors.live.media',
  tool: 'errors.live.tool',
  connect: 'errors.live.connect',
  protocol: 'errors.live.protocol',
  internal: 'errors.live.internal',
};

export function localizeLiveEventError(
  code: string | undefined,
  message: string | undefined,
  locale: Locale,
): string {
  const detail = (message ?? '').trim();
  const captureUnavailable = detail.match(/screen capture unavailable:\s*(.*)/i);
  if (captureUnavailable) {
    return t(locale, 'errors.live.screenCaptureUnavailable', {
      detail: captureUnavailable[1].trim(),
    });
  }
  if (detail === 'tool execution is not configured' || detail === 'tool bridge is not configured') {
    return t(locale, 'errors.live.toolNotConfigured');
  }
  const enqueueFailed = detail.match(/enqueue tool call:\s*(.*)/i);
  if (enqueueFailed) {
    return t(locale, 'errors.live.toolEnqueueFailed', { detail: enqueueFailed[1].trim() });
  }
  if (code && LIVE_ERROR_KEYS[code]) {
    return t(locale, LIVE_ERROR_KEYS[code]);
  }
  if (detail) {
    return localizeSidecarMessage(detail, locale);
  }
  return t(locale, 'errors.live.sessionFailed');
}

export function localizeErrorMessage(error: unknown, locale: Locale): string {
  const cleaned = cleanErrorMessage(error);
  if (!cleaned) {
    return '';
  }
  return localizeSidecarMessage(cleaned, locale);
}
