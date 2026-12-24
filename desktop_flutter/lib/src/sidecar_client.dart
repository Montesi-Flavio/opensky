import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path/path.dart' as p;

import 'i18n/errors.dart';
import 'models.dart';

class SidecarException implements Exception {
  SidecarException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// Starts the Go sidecar and talks JSON-RPC 2.0 to it over NDJSON stdio.
///
/// Port of desktop/src/main/sidecar.ts.
class SidecarClient {
  SidecarClient({
    required this.binaryPath,
    required this.args,
    this.logPath,
    this.environment,
  });

  /// Largest base64 PCM frame accepted from the microphone.
  static const maxPcmBase64Length = 2000000;

  final String binaryPath;
  final List<String> args;
  final String? logPath;

  /// The sidecar's whole environment; null inherits the app's.
  final Map<String, String>? environment;

  /// Builds the exception for a JSON-RPC error reply (the main engine uses
  /// it to localize the message); null keeps the sidecar's own message.
  SidecarException Function(RpcErrorInfo info)? errorFactory;

  final _status = StreamController<SidecarStatus>.broadcast();
  final _live = StreamController<LiveEvent>.broadcast();
  final _pending = <int, Completer<Object?>>{};

  Process? _process;
  bool _stdinOpen = false;
  bool _stopping = false;
  int _nextId = 1;
  IOSink? _log;
  SidecarStatus _lastStatus =
      const SidecarStatus(alive: false, message: 'starting sidecar…');

  Stream<SidecarStatus> get status => _status.stream;

  /// `live.event` notifications of realtime sessions.
  Stream<LiveEvent> get liveEvents => _live.stream;
  SidecarStatus get lastStatus => _lastStatus;
  bool get isRunning => _process != null && _stdinOpen;

  Future<void> start() async {
    if (_process != null) {
      return;
    }
    _stopping = false;
    await _openLog();

    final Process process;
    try {
      final env = environment;
      process = await Process.start(
        binaryPath,
        args,
        environment: env,
        includeParentEnvironment: env == null,
      );
    } on ProcessException catch (error) {
      final detail = error.message.trim();
      _emitStatus(SidecarStatus(
        alive: false,
        message: 'failed to start sidecar: '
            '${detail.isEmpty ? 'error ${error.errorCode}' : detail}',
      ));
      await _closeLog();
      return;
    } on Object catch (error) {
      _emitStatus(SidecarStatus(alive: false, message: 'failed to start sidecar: $error'));
      await _closeLog();
      return;
    }

    _process = process;
    _stdinOpen = true;
    process.stdin.done.catchError((Object error) {
      _stdinOpen = false;
      _logLine('[stdin error] $error');
    });

    final stdoutDone = Completer<void>();
    final stderrDone = Completer<void>();
    process.stdout
        .transform(const Utf8Decoder(allowMalformed: true))
        .transform(const LineSplitter())
        .listen(handleLine, onDone: stdoutDone.complete, onError: (_) {});
    process.stderr.listen(
      (chunk) => _log?.add(chunk),
      onDone: stderrDone.complete,
      onError: (_) {},
    );

    unawaited(process.exitCode.then((code) async {
      if (identical(_process, process)) {
        _process = null;
      }
      _stdinOpen = false;
      final message = 'sidecar exited (code=$code)';
      _rejectPending(SidecarException(message));
      if (!_stopping) {
        _emitStatus(SidecarStatus(alive: false, message: message));
      }
      await Future.wait([stdoutDone.future, stderrDone.future])
          .timeout(const Duration(seconds: 1), onTimeout: () => const []);
      await _closeLog();
    }));

    _emitStatus(SidecarStatus(alive: true, pid: process.pid));
  }

  Future<Object?> request(String method, [Object? params]) {
    final process = _process;
    if (process == null || !_stdinOpen) {
      return Future.error(SidecarException('sidecar is not running'));
    }
    final id = _nextId++;
    final completer = Completer<Object?>();
    _pending[id] = completer;
    try {
      _write(process, {
        'jsonrpc': '2.0',
        'id': id,
        'method': method,
        'params': ?params,
      });
    } on Object catch (error) {
      _pending.remove(id);
      return Future.error(SidecarException('failed to write to sidecar: $error'));
    }
    return completer.future;
  }

  void notify(String method, [Object? params]) {
    final process = _process;
    if (process == null || !_stdinOpen) {
      throw SidecarException('sidecar is not running');
    }
    try {
      _write(process, {
        'jsonrpc': '2.0',
        'method': method,
        'params': ?params,
      });
    } on Object catch (error) {
      _logLine('[notify error] $error');
      throw SidecarException('failed to write to sidecar: $error');
    }
  }

  Future<void> ping() => request('ping');

  Future<ConfigView> getConfig() async =>
      ConfigView.fromJson(asJsonMap(await request('config.get')));

  Future<List<RunMeta>> listRuns({int? limit}) async {
    final result = asJsonMap(await request('runs.list', {'limit': ?limit}));
    final runs = result['runs'];
    return [
      if (runs is List)
        for (final run in runs) RunMeta(asJsonMap(run)),
    ];
  }

  Future<RunDetail> getRun(String runId) async =>
      RunDetail.fromJson(asJsonMap(await request('runs.get', {'runId': runId})));

  Future<void> clearRuns() => request('runs.clear');

  /// The foreground window, in physical screen pixels.
  Future<WindowInfo?> activeWindow() async => WindowInfo.tryParse(await request('window.active'));

  Future<void> focusWindow(String windowId) => request('window.focus', {'windowId': windowId});

  /// Answers an approval; [always] with [allow] also allows this kind of
  /// action in this application from now on, when the request is grantable.
  Future<void> confirm(String requestId, bool allow, {bool always = false}) => request(
        'confirm.response',
        {'requestId': requestId, 'allow': allow, if (always && allow) 'always': true},
      );

  /// The standing "always allow" grants, newest first.
  Future<List<ApprovalGrant>> listGrants() async {
    final result = asJsonMap(await request('approvals.grants.list'));
    final grants = result['grants'];
    return [
      if (grants is List)
        for (final grant in grants) ApprovalGrant(asJsonMap(grant)),
    ];
  }

  /// Revokes one grant by [id], or all of them when [id] is null.
  Future<void> revokeGrants({String? id}) =>
      request('approvals.grants.revoke', id == null ? {'all': true} : {'id': id});

  Future<List<LiveProviderInfo>> listLiveProviders() async {
    final result = asJsonMap(await request('live.providers.list'));
    final providers = result['providers'];
    return [
      if (providers is List)
        for (final provider in providers)
          if (provider is Map) LiveProviderInfo.fromJson(asJsonMap(provider)),
    ];
  }

  Future<LiveStartResult> liveStart(LiveStartParams params) async {
    if (params.provider.trim().isEmpty) {
      throw SidecarException('live.start requires a provider');
    }
    return LiveStartResult.fromJson(asJsonMap(await request('live.start', params.toJson())));
  }

  /// Streams one microphone frame (base64 PCM16) as a `live.audio` notification.
  void liveAudio(String sessionId, int seq, String pcmBase64, {int sampleRate = 16000, int? timestampMs}) {
    if (sessionId.isEmpty) {
      throw SidecarException('invalid live.audio parameters');
    }
    if (pcmBase64.length > maxPcmBase64Length) {
      throw SidecarException('live audio frame is too large');
    }
    notify('live.audio', {
      'sessionId': sessionId,
      'seq': seq,
      'pcm': pcmBase64,
      'sampleRate': sampleRate,
      'timestampMs': timestampMs ?? DateTime.now().millisecondsSinceEpoch,
    });
  }

  Future<void> liveText(String sessionId, String text) {
    final trimmed = text.trim();
    if (sessionId.isEmpty || trimmed.isEmpty) {
      return Future.error(SidecarException('live.text requires sessionId and text'));
    }
    return request('live.text', {'sessionId': sessionId, 'text': trimmed});
  }

  Future<void> liveInterrupt(String sessionId) {
    if (sessionId.isEmpty) {
      return Future.error(SidecarException('live.interrupt requires sessionId'));
    }
    return request('live.interrupt', {'sessionId': sessionId});
  }

  Future<void> liveStop(String sessionId) => request('live.stop', {'sessionId': sessionId});

  Future<AgentStartResult> agentStart(AgentStartParams params) async {
    if (params.planner.trim().isEmpty) {
      throw SidecarException('agent.start requires a planner');
    }
    return AgentStartResult.fromJson(asJsonMap(await request('agent.start', params.toJson())));
  }

  /// Appends one push-to-talk frame (base64 PCM16) to the current utterance.
  void agentAudio(String sessionId, int seq, String pcmBase64, {int sampleRate = 16000, int? timestampMs}) {
    if (sessionId.isEmpty) {
      throw SidecarException('invalid agent.audio parameters');
    }
    if (pcmBase64.length > maxPcmBase64Length) {
      throw SidecarException('agent audio frame is too large');
    }
    notify('agent.audio', {
      'sessionId': sessionId,
      'seq': seq,
      'pcm': pcmBase64,
      'sampleRate': sampleRate,
      'timestampMs': timestampMs ?? DateTime.now().millisecondsSinceEpoch,
    });
  }

  /// Ends the utterance; answers once it is transcribed and submitted.
  Future<void> agentAudioCommit(String sessionId) => _agentRequest('agent.audio.commit', sessionId);

  Future<void> agentText(String sessionId, String text) {
    final trimmed = text.trim();
    if (trimmed.isEmpty) return Future.error(SidecarException('agent.text requires sessionId and text'));
    return _agentRequest('agent.text', sessionId, {'text': trimmed});
  }

  Future<void> agentInterrupt(String sessionId) => _agentRequest('agent.interrupt', sessionId);

  Future<void> agentStop(String sessionId) => _agentRequest('agent.stop', sessionId);

  Future<void> _agentRequest(String method, String sessionId, [Map<String, Object?> fields = const {}]) {
    if (sessionId.isEmpty) {
      return Future.error(SidecarException('agent voice request requires sessionId'));
    }
    return request(method, {'sessionId': sessionId, ...fields});
  }

  /// Answers a pending coding handoff and returns its new status. [path] may
  /// only come from the native folder picker.
  Future<String> resolveHarnessChoice({
    required String pendingId,
    required String action,
    String? workspaceId,
    String? harness,
    String? prompt,
    String? path,
  }) async {
    String? value(String? text) => (text ?? '').trim().isEmpty ? null : text!.trim();
    final result = asJsonMap(await request('harness.choice.resolve', {
      'pendingId': pendingId,
      'action': action,
      'workspaceId': ?value(workspaceId),
      'harness': ?value(harness),
      'prompt': ?value(prompt),
      'path': ?value(path),
    }));
    return result['status'] is String ? result['status'] as String : '';
  }

  /// Closes stdin so the sidecar exits on EOF, then kills it after [timeout].
  Future<void> shutdown({Duration timeout = const Duration(seconds: 2)}) async {
    final process = _process;
    if (process == null) {
      return;
    }
    _stopping = true;
    _stdinOpen = false;
    try {
      await process.stdin.close().timeout(timeout, onTimeout: () => null);
    } on Object {
      // The pipe may already be gone.
    }
    try {
      await process.exitCode.timeout(timeout);
    } on TimeoutException {
      process.kill();
      await process.exitCode.timeout(const Duration(seconds: 1), onTimeout: () => -1);
    }
    _process = null;
  }

  Future<void> dispose() async {
    await shutdown();
    await Future.wait([_status.close(), _live.close()]);
  }

  @visibleForTesting
  void handleLine(String rawLine) {
    final line = rawLine.trim();
    if (line.isEmpty) {
      return;
    }
    final Object? decoded;
    try {
      decoded = jsonDecode(line);
    } on FormatException {
      _logLine('[invalid stdout line] $line');
      return;
    }
    if (decoded is! Map) {
      _logLine('[invalid stdout line] $line');
      return;
    }
    final message = asJsonMap(decoded);
    final method = message['method'];
    final params = message['params'];
    if (method == 'live.event' && params is Map) {
      if (!_live.isClosed) _live.add(LiveEvent(asJsonMap(params)));
      return;
    }

    final rawId = message['id'];
    if (rawId == null) {
      return;
    }
    final id = rawId is num ? rawId.toInt() : int.tryParse('$rawId');
    final completer = id == null ? null : _pending.remove(id);
    if (completer == null) {
      return;
    }
    final error = message['error'];
    if (error != null) {
      final map = asJsonMap(error);
      final data = map['data'] is Map ? asJsonMap(map['data']) : const <String, dynamic>{};
      final code = map['code'];
      final text = map['message'];
      final info = RpcErrorInfo(
        rpcCode: code is num ? code.toInt() : null,
        appCode: data['code'] is String ? data['code'] as String : null,
        message: text is String ? text : 'sidecar RPC error',
        detail: data['detail'] is String ? data['detail'] as String : null,
      );
      completer.completeError(errorFactory?.call(info) ?? SidecarException(info.message));
    } else {
      completer.complete(message['result']);
    }
  }

  void _write(Process process, Map<String, Object?> message) {
    // Encode explicitly: Process.stdin defaults to the ANSI code page on Windows.
    process.stdin.add(utf8.encode('${jsonEncode(message)}\n'));
  }

  void _rejectPending(SidecarException error) {
    final pending = _pending.values.toList();
    _pending.clear();
    for (final completer in pending) {
      completer.completeError(error);
    }
  }

  void _emitStatus(SidecarStatus status) {
    _lastStatus = status;
    if (!_status.isClosed) {
      _status.add(status);
    }
  }

  Future<void> _openLog() async {
    final path = logPath;
    if (path == null || _log != null) {
      return;
    }
    try {
      await Directory(p.dirname(path)).create(recursive: true);
      _log = File(path).openWrite(mode: FileMode.append);
    } on Object {
      _log = null;
    }
  }

  Future<void> _closeLog() async {
    final log = _log;
    _log = null;
    try {
      await log?.close();
    } on Object {
      // Logging is best effort.
    }
  }

  void _logLine(String line) {
    _log?.writeln(line);
  }
}
