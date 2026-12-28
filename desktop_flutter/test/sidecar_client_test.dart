import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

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

  test('AgentStartParams sends only what is set', () {
    expect(const AgentStartParams().toJson(), {'planner': 'minimax'});
    expect(const AgentStartParams(planner: 'claude', model: ' m ').toJson(), {'planner': 'claude', 'model': 'm'});
    expect(const AgentStartParams(model: ' ').toJson(), {'planner': 'minimax'});
    expect(
      const AgentStartParams(fileSearch: true, saveTranscript: true, continueRunId: ' r1 ').toJson(),
      {'planner': 'minimax', 'fileSearch': true, 'saveTranscript': true, 'continueRunId': 'r1'},
    );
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

    test('an agent turn: recorded audio, transcript, answer and speech', () async {
      // A stand-in for MiniMax: speech-to-text, planner and text-to-speech.
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final calls = <String>[];
      final keys = <String?>{};
      var audioBytes = 0;
      server.listen((request) async {
        final body = await request.fold<int>(0, (sum, chunk) => sum + chunk.length);
        final call = request.uri.pathSegments.last;
        calls.add(call);
        keys.add(request.headers.value('authorization'));
        if (call == 'speech_to_text') audioBytes = body;
        request.response
          ..headers.contentType = ContentType.json
          ..write(jsonEncode(switch (call) {
            'speech_to_text' => {'text': 'che ore sono?'},
            'completions' => {
                'choices': [
                  {
                    'finish_reason': 'stop',
                    'message': {'role': 'assistant', 'content': 'Sono le tre.'},
                  },
                ],
              },
            _ => {
                'data': {'audio': '01000200', 'status': 2},
                'extra_info': {'audio_sample_rate': 24000, 'audio_format': 'pcm', 'audio_channel': 1},
                'base_resp': {'status_code': 0},
              },
          }));
        await request.response.close();
      });
      final dataDir = await Directory.systemTemp.createTemp('dive-agent-');
      final settings = AppSettings(plannerBaseUrl: 'http://127.0.0.1:${server.port}/v1');
      final client = SidecarClient(
        binaryPath: binary,
        args: buildSidecarArgs(settings: settings, env: const {'ICODE_DIVE_BRIDGE': 'mock'}, dataDir: dataDir.path),
        environment: buildSidecarEnvironment(Platform.environment, const {ApiKeyKind.planner: 'test-key'}),
      );
      addTearDown(() async {
        await client.dispose();
        await server.close(force: true);
        await dataDir.delete(recursive: true);
      });
      await client.start();
      final events = <LiveEvent>[];
      client.liveEvents.listen(events.add);
      final started = await client.agentStart(const AgentStartParams(saveTranscript: true));
      expect(started.state, LiveState.ready);
      final frame = base64Encode(Uint8List(640));
      for (var i = 0; i < 25; i++) {
        client.agentAudio(started.sessionId, i, frame);
      }
      await client.agentAudioCommit(started.sessionId).timeout(const Duration(seconds: 15));
      await pumpEventQueue();
      expect(calls, ['speech_to_text', 'completions', 't2a_v2']);
      expect(keys, {'Bearer test-key'});
      expect(audioBytes, greaterThan(25 * 640), reason: 'every frame arrived before the commit');
      final types = [for (final event in events) event.type == 'state' ? event.state!.name : event.type];
      expect(types, containsAllInOrder(['transcribing', 'input_transcript', 'thinking', 'output_text']));
      expect(events.firstWhere((e) => e.type == 'input_transcript').text, 'che ore sono?');
      expect(events.firstWhere((e) => e.type == 'output_audio').pcm, base64Encode([1, 0, 2, 0]));
      await client.agentStop(started.sessionId);
      expect((await client.listRuns()).single.runId, isNotEmpty);
    }, timeout: const Timeout(Duration(seconds: 30)));

    for (final provider in agentProviders) {
      test('the sidecar takes the flags and keys of $provider', () async {
        final dataDir = await Directory.systemTemp.createTemp('dive-provider-');
        final settings = AppSettings(agentProvider: provider, speechProvider: 'qwen', liveWorkspaceId: 'ws-1');
        final client = SidecarClient(
          binaryPath: binary,
          args: buildSidecarArgs(settings: settings, env: const {'ICODE_DIVE_BRIDGE': 'mock'}, dataDir: dataDir.path),
          environment: buildSidecarEnvironment(
            Platform.environment,
            {for (final kind in settings.neededKeys) kind: 'test-key'},
          ),
        );
        addTearDown(() async {
          await client.dispose();
          await dataDir.delete(recursive: true);
        });
        await client.start();
        await client.ping();
        final started = await client.agentStart(AgentStartParams(planner: provider, model: settings.agentModel));
        expect(started.state, LiveState.ready);
        expect(started.model, settings.agentModel);
        await client.agentStop(started.sessionId);
      }, timeout: const Timeout(Duration(seconds: 30)));
    }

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

      await controller.saveSettings(controller.settings.copyWith(
        policy: 'auto',
        voiceMode: 'realtime',
        liveProvider: 'mock',
      ));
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
