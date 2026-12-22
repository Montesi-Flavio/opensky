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

    test('routes live.event notifications', () async {
      final live = client.liveEvents.first;
      client.handleLine(
        '{"jsonrpc":"2.0","method":"live.event","params":{"type":"state","sessionId":"s1","state":"listening"}}',
      );
      final event = await live;
      expect(event.type, 'state');
      expect(event.sessionId, 's1');
      expect(event.state, LiveState.listening);
    });

    test('ignores blank, invalid, unknown and unmatched lines', () {
      expect(() => client.handleLine(''), returnsNormally);
      expect(() => client.handleLine('not json'), returnsNormally);
      expect(() => client.handleLine('[1,2]'), returnsNormally);
      expect(() => client.handleLine('{"jsonrpc":"2.0","method":"event","params":{"type":"x"}}'), returnsNormally);
      expect(() => client.handleLine('{"jsonrpc":"2.0","id":99,"result":{}}'), returnsNormally);
    });

    test('request fails when the sidecar is not running', () {
      expect(client.request('ping'), throwsA(isA<SidecarException>()));
      expect(() => client.liveAudio('s', 0, 'AAAA'), throwsA(isA<SidecarException>()));
      expect(() => client.liveAudio('', 0, 'AAAA'), throwsA(isA<SidecarException>()));
      expect(client.liveText('s', '  '), throwsA(isA<SidecarException>()));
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

  test('LiveEvent decodes tool input given as JSON text', () {
    const event = LiveEvent({'type': 'tool_call', 'name': 'click', 'arguments': '{"x":10,"y":20}'});
    expect(event.toolInput, {'x': 10, 'y': 20});
    const audio = LiveEvent({'type': 'output_audio', 'pcm': 'AAAA', 'sampleRate': 24000});
    expect(audio.withoutAudio.containsKey('pcm'), isFalse);
  });

  test('LiveStartParams trims and drops empty values', () {
    const params = LiveStartParams(
      provider: ' qwen ',
      model: '',
      workspaceId: ' ws-1 ',
      outputAudio: true,
      video: LiveVideoConfig(enabled: true, fps: 1),
    );
    expect(params.toJson(), {
      'provider': 'qwen',
      'workspaceId': 'ws-1',
      'outputAudio': true,
      'video': {'enabled': true, 'fps': 1},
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

    test('ping, config, providers and a typed mock live session', () async {
      final dataDir = await Directory.systemTemp.createTemp('dive-test-');
      final client = SidecarClient(
        binaryPath: binary,
        args: ['--policy', 'review', '--data-dir', dataDir.path, '--bridge', 'mock', '--enable-mock-provider'],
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

      final providers = await client.listLiveProviders();
      final mock = providers.firstWhere((provider) => provider.id == 'mock');
      expect(mock.defaultModel, isNotEmpty);

      final events = <LiveEvent>[];
      final turnEnd = Completer<void>();
      client.liveEvents.listen((event) {
        events.add(event);
        if (event.type == 'turn_end' && !turnEnd.isCompleted) turnEnd.complete();
      });
      final started = await client.liveStart(const LiveStartParams(
        provider: 'mock',
        video: LiveVideoConfig(enabled: false),
      ));
      expect(started.sessionId, isNotEmpty);
      await client.liveText(started.sessionId, 'apri il menù e scrivi “città”');
      await turnEnd.future.timeout(const Duration(seconds: 15));
      final reply = events
          .where((e) => e.type == 'output_text')
          .map((e) => e.delta ?? e.text ?? '')
          .join();
      expect(reply, contains('città'));
      await client.liveStop(started.sessionId);

      final runs = await client.listRuns(limit: 10);
      if (runs.isNotEmpty) {
        final detail = await client.getRun(runs.first.runId);
        expect(detail.meta.runId, runs.first.runId);
      }
      await client.clearRuns();
      expect(await client.listRuns(), isEmpty);

      await client.shutdown();
      expect(client.isRunning, isFalse);
    }, timeout: const Timeout(Duration(seconds: 30)));

    test('saving settings restarts the sidecar with them', () async {
      final dir = await Directory.systemTemp.createTemp('dive-restart-');
      final settingsPath = p.join(dir.path, 'settings.json');
      final controller = AppController(
        // The offline mock provider is opt-in since upstream 73022c1.
        sidecarFactory: (args, _) => SidecarClient(binaryPath: binary, args: [...args, '--enable-mock-provider']),
        dataDir: p.join(dir.path, 'data'),
        settingsPath: settingsPath,
        environment: const {'ICODE_DIVE_BRIDGE': 'mock'},
        keepAwake: _NoopKeepAwake(),
      );
      addTearDown(() async {
        await controller.shutdown();
        await dir.delete(recursive: true);
      });

      await controller.init();
      final firstPid = controller.requireClient().lastStatus.pid;
      expect(controller.sidecarAlive, isTrue, reason: controller.sidecarMessage);

      await controller.saveSettings(controller.settings.copyWith(policy: 'auto', liveProvider: 'mock'));
      expect(controller.sidecarAlive, isTrue);
      expect(controller.requireClient().lastStatus.pid, isNot(firstPid));
      expect(controller.config?.policy, 'auto');
      expect(loadSettingsFile(settingsPath).policy, 'auto');

      await expectLater(
        controller.saveSettings(controller.settings.copyWith(liveProvider: 'qwen', liveWorkspaceId: '')),
        throwsA(isA<SettingsException>()),
      );
      expect(loadSettingsFile(settingsPath).liveProvider, 'mock');

      // A typed turn opens a session with the saved provider.
      await controller.sendLiveText('hello');
      expect(controller.liveActive, isTrue);
      await expectLater(
        controller.saveSettings(controller.settings.copyWith(policy: 'review')),
        throwsA(isA<SettingsException>()),
      );
      await controller.stopLive();
      expect(controller.liveActive, isFalse);
    }, timeout: const Timeout(Duration(seconds: 30)));
  }, skip: File(resolveSidecarBinary(const {})).existsSync() ? false : 'sidecar binary not built');
}

class _NoopKeepAwake extends KeepAwake {
  @override
  void set(bool active) {}
}
