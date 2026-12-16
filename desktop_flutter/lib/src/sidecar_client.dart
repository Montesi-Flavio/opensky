import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path/path.dart' as p;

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

  /// Largest base64 PCM frame accepted from the voice pipeline.
  static const maxPcmBase64Length = 2000000;

  final String binaryPath;
  final List<String> args;
  final String? logPath;

  /// The sidecar's whole environment; null inherits the app's.
  final Map<String, String>? environment;

  final _events = StreamController<RunEvent>.broadcast();
  final _status = StreamController<SidecarStatus>.broadcast();
  final _voice = StreamController<VoiceEvent>.broadcast();
  final _ptt = StreamController<PttEvent>.broadcast();
  final _previewEvents = StreamController<PreviewEvent>.broadcast();
  final _previewEnds = StreamController<PreviewEnd>.broadcast();
  final _pending = <int, Completer<Object?>>{};

  Process? _process;
  bool _stdinOpen = false;
  bool _stopping = false;
  int _nextId = 1;
  IOSink? _log;
  SidecarStatus _lastStatus =
      const SidecarStatus(alive: false, message: 'starting sidecar…');

  Stream<RunEvent> get events => _events.stream;
  Stream<SidecarStatus> get status => _status.stream;
  Stream<VoiceEvent> get voiceEvents => _voice.stream;
  Stream<PttEvent> get pttEvents => _ptt.stream;
  Stream<PreviewEvent> get previewEvents => _previewEvents.stream;
  Stream<PreviewEnd> get previewEnds => _previewEnds.stream;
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

  Future<ModelCheckResult> checkModel() async =>
      ModelCheckResult.fromJson(asJsonMap(await request('model.check')));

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

  Future<SubmitResult> submitTask(String text) async =>
      SubmitResult.fromJson(asJsonMap(await request('task.submit', {'text': text})));

  Future<void> stopTask() => request('stop', const <String, Object?>{});

  /// Starts a dry-run preview: the model plans from one observation of the
  /// foreground window and nothing is executed or saved to history.
  Future<PreviewStartResult> startPreview(String text) async =>
      PreviewStartResult.fromJson(asJsonMap(await request('preview.start', {'text': text})));

  Future<void> cancelPreview(String previewId) =>
      request('preview.cancel', {'previewId': previewId});

  /// The foreground window, in physical screen pixels.
  Future<WindowInfo?> activeWindow() async => WindowInfo.tryParse(await request('window.active'));

  Future<void> focusWindow(String windowId) => request('window.focus', {'windowId': windowId});

  Future<void> confirm(String requestId, bool allow) =>
      request('confirm.response', {'requestId': requestId, 'allow': allow});

  Future<VoiceStartResult> voiceStart(int sampleRate, int channels, String format) async =>
      VoiceStartResult.fromJson(asJsonMap(await request('voice.start', {
        'sampleRate': sampleRate,
        'channels': channels,
        'format': format,
      })));

  void voicePcm(String sessionId, int seq, String pcmBase64) {
    if (sessionId.isEmpty) {
      throw SidecarException('invalid voice.pcm parameters');
    }
    if (pcmBase64.length > maxPcmBase64Length) {
      throw SidecarException('voice frame is too large');
    }
    notify('voice.pcm', {'sessionId': sessionId, 'seq': seq, 'pcm': pcmBase64});
  }

  Future<void> voiceStop(String sessionId) => request('voice.stop', {'sessionId': sessionId});

  Future<void> voiceCancel(String sessionId) => request('voice.cancel', {'sessionId': sessionId});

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
    await Future.wait([
      _events.close(),
      _status.close(),
      _voice.close(),
      _ptt.close(),
      _previewEvents.close(),
      _previewEnds.close(),
    ]);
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
    if (method is String && params is Map) {
      final data = asJsonMap(params);
      switch (method) {
        case 'event':
          _events.add(RunEvent(data));
          return;
        case 'voice.event':
          _voice.add(VoiceEvent(data));
          return;
        case 'ptt.event':
          _ptt.add(PttEvent(data));
          return;
        case 'preview.event':
          _previewEvents.add(PreviewEvent.fromJson(data));
          return;
        case 'preview.end':
          _previewEnds.add(PreviewEnd.fromJson(data));
          return;
      }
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
      final text = asJsonMap(error)['message'];
      completer.completeError(SidecarException(text is String ? text : 'sidecar RPC error'));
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
