import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/app_controller.dart';
import 'package:icode_dive_desktop/src/keep_awake.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/paths.dart';
import 'package:icode_dive_desktop/src/settings.dart';
import 'package:icode_dive_desktop/src/sidecar_client.dart';
import 'package:path/path.dart' as p;

void main() {
  group('handleLine', () {
    late SidecarClient client;

    setUp(() => client = SidecarClient(binaryPath: 'missing', args: const []));

    test('routes notifications to their streams', () async {
      final event = client.events.first;
      final voice = client.voiceEvents.first;
      final ptt = client.pttEvents.first;

      client
        ..handleLine('{"jsonrpc":"2.0","method":"event","params":{"type":"state","state":"planning"}}')
        ..handleLine('{"jsonrpc":"2.0","method":"voice.event","params":{"type":"voice_state","state":"listening","sessionId":"v1"}}')
        ..handleLine('{"jsonrpc":"2.0","method":"ptt.event","params":{"action":"pressed"}}');

      final run = await event;
      expect(run.type, 'state');
      expect(run.state, SidecarState.planning);
      expect((await voice).state, VoiceState.listening);
      expect((await ptt).action, 'pressed');
    });

    test('ignores blank, invalid and unmatched lines', () {
      expect(() => client.handleLine(''), returnsNormally);
      expect(() => client.handleLine('not json'), returnsNormally);
      expect(() => client.handleLine('[1,2]'), returnsNormally);
      expect(() => client.handleLine('{"jsonrpc":"2.0","id":99,"result":{}}'), returnsNormally);
    });

    test('request fails when the sidecar is not running', () {
      expect(client.request('ping'), throwsA(isA<SidecarException>()));
      expect(() => client.voicePcm('s', 0, 'AAAA'), throwsA(isA<SidecarException>()));
    });

    test('start reports a missing binary as not alive', () async {
      final missing = SidecarClient(
        binaryPath: p.join(Directory.systemTemp.path, 'no-such-sidecar.exe'),
        args: const [],
      );
      final status = missing.status.first;
      await missing.start();
      final reported = await status;
      expect(reported.alive, isFalse);
      expect(reported.message, startsWith('failed to start sidecar'));
    });
  });

  test('isInsideDir', () {
    final base = p.join(Directory.systemTemp.path, 'dive-data');
    expect(isInsideDir(p.join(base, 'runs', 'f.jpg'), base), isTrue);
    expect(isInsideDir(base, base), isTrue);
    expect(isInsideDir(p.join(base, '..', 'other.jpg'), base), isFalse);
    expect(isInsideDir('${base}x${p.separator}f.jpg', base), isFalse);
    if (Platform.isWindows) {
      expect(isInsideDir(p.join(base.toUpperCase(), 'f.jpg'), base), isTrue);
    }
  });

  group('real sidecar', () {
    final binary = resolveSidecarBinary(const {});

    test('ping, config and unicode task text round-trip', () async {
      final dataDir = await Directory.systemTemp.createTemp('dive-test-');
      final client = SidecarClient(
        binaryPath: binary,
        args: ['--policy', 'review', '--data-dir', dataDir.path, '--bridge', 'mock'],
      );
      addTearDown(() async {
        await client.dispose();
        await dataDir.delete(recursive: true);
      });

      await client.start();
      expect(client.lastStatus.alive, isTrue);
      await client.ping();
      final config = await client.getConfig();
      expect(config.version, isNotEmpty);
      expect(config.bridge, 'mock');

      final events = <RunEvent>[];
      final ended = Completer<void>();
      client.events.listen((event) {
        events.add(event);
        if (event.type == 'run_end' && !ended.isCompleted) {
          ended.complete();
        }
      });
      final result = await client.submitTask('apri il menù e scrivi “città”');
      expect(result.accepted, isTrue);
      await client.stopTask();
      await ended.future.timeout(const Duration(seconds: 15));
      expect(events.map((e) => e.type), contains('run_end'));

      // History and model check.
      final check = await client.checkModel();
      expect(check.provider, isNotEmpty);
      final runs = await client.listRuns(limit: 10);
      expect(runs.map((r) => r.taskId), contains(result.taskId));
      final run = runs.firstWhere((r) => r.taskId == result.taskId);
      expect(run.text, 'apri il menù e scrivi “città”');
      final detail = await client.getRun(run.runId);
      expect(detail.meta.runId, run.runId);
      expect(detail.events.map((e) => e.type), contains('run_end'));
      await client.clearRuns();
      expect(await client.listRuns(), isEmpty);

      await client.shutdown();
      expect(client.isRunning, isFalse);
    }, timeout: const Timeout(Duration(seconds: 30)));

    test('a dry-run preview plans without executing or saving a run', () async {
      final dataDir = await Directory.systemTemp.createTemp('dive-preview-');
      final client = SidecarClient(
        binaryPath: binary,
        args: ['--policy', 'review', '--data-dir', dataDir.path, '--bridge', 'mock'],
      );
      addTearDown(() async {
        await client.dispose();
        await dataDir.delete(recursive: true);
      });
      await client.start();

      final events = <PreviewEvent>[];
      client.previewEvents.listen(events.add);
      final ended = client.previewEnds.first;
      final started = await client.startPreview('Look at the current window and show what you would do next.');
      expect(started.accepted, isTrue);
      expect(started.previewId, isNotEmpty);

      final end = await ended.timeout(const Duration(seconds: 20));
      expect(end.previewId, started.previewId);
      expect(end.dryRun, isTrue);
      expect(end.error ?? '', isEmpty);
      expect(events, isNotEmpty);
      expect(events.every((e) => e.previewId == started.previewId), isTrue);
      final planned = events.where((e) => e.event.type == 'tool_call' && e.event.planned).toList();
      expect(end.plannedCount, planned.length);
      expect(end.summary, contains('Nothing was clicked or typed'));
      // A preview never becomes a run in history.
      expect(await client.listRuns(), isEmpty);
    }, timeout: const Timeout(Duration(seconds: 30)));

    test('saving settings restarts the sidecar with them', () async {
      final dir = await Directory.systemTemp.createTemp('dive-restart-');
      final settingsPath = p.join(dir.path, 'settings.json');
      final controller = AppController(
        sidecarFactory: (args, _) => SidecarClient(binaryPath: binary, args: args),
        dataDir: p.join(dir.path, 'data'),
        settingsPath: settingsPath,
        environment: const {'ICODE_DIVE_BRIDGE': 'mock'},
        isWindows: false,
        keepAwake: _NoopKeepAwake(),
      );
      addTearDown(() async {
        await controller.shutdown();
        await dir.delete(recursive: true);
      });

      await controller.init();
      final firstPid = controller.requireClient().lastStatus.pid;
      expect(controller.sidecarAlive, isTrue, reason: controller.sidecarMessage);

      await controller.saveSettings(controller.settings.copyWith(policy: 'auto', model: 'm1'));
      expect(controller.sidecarAlive, isTrue);
      expect(controller.requireClient().lastStatus.pid, isNot(firstPid));
      expect(controller.config?.policy, 'auto');
      expect(loadSettingsFile(settingsPath).policy, 'auto');

      await expectLater(
        controller.saveSettings(controller.settings.copyWith(provider: 'openai-compatible', baseUrl: '')),
        throwsA(isA<SettingsException>()),
      );
      expect(loadSettingsFile(settingsPath).provider, 'mock');
    }, timeout: const Timeout(Duration(seconds: 30)));
  }, skip: File(resolveSidecarBinary(const {})).existsSync() ? false : 'sidecar binary not built');
}

class _NoopKeepAwake extends KeepAwake {
  @override
  void set(bool active) {}
}
