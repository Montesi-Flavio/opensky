import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/app_controller.dart';
import 'package:icode_dive_desktop/src/keep_awake.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/settings.dart';
import 'package:icode_dive_desktop/src/sidecar_client.dart';

class _NoopKeepAwake extends KeepAwake {
  @override
  void set(bool active) {}
}

/// Records how sessions are started.
class _FakeClient extends SidecarClient {
  _FakeClient() : super(binaryPath: 'missing', args: const []);

  final started = <Map<String, Object>>[];
  Object? failure;
  LiveState state = LiveState.listening;

  @override
  Future<void> start() async {}

  // Survives the restart that saving settings does.
  @override
  bool get isRunning => true;

  @override
  SidecarStatus get lastStatus => const SidecarStatus(alive: true);

  @override
  Future<void> ping() async {}

  @override
  Future<ConfigView> getConfig() async => const ConfigView(version: 'test', bridge: 'mock');

  @override
  Future<void> dispose() async {}

  @override
  Future<LiveStartResult> liveStart(LiveStartParams params) async {
    started.add(params.toJson());
    if (failure case final error?) throw error;
    return LiveStartResult(sessionId: 's${started.length}', provider: 'mock', state: state);
  }

  @override
  Future<AgentStartResult> agentStart(AgentStartParams params) async {
    started.add(params.toJson());
    return AgentStartResult(sessionId: 'a${started.length}', state: LiveState.ready);
  }

  @override
  Future<void> agentText(String sessionId, String text) async => agentTexts.add(text);

  @override
  Future<void> agentStop(String sessionId) async {}

  final agentTexts = <String>[];

  @override
  Future<void> liveStop(String sessionId) async {}

  @override
  Future<void> liveText(String sessionId, String text) async {}

  @override
  Future<void> clearRuns() async {}
}

/// Which conversation the last session was asked to continue.
Map<String, Object?> _asked(_FakeClient client) => {
      for (final key in ['saveTranscript', 'continueRunId', 'continueRecent']) key: ?client.started.last[key],
    };

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late _FakeClient client;

  setUp(() {
    // No microphone here: sessions open, then report that.
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(
      const MethodChannel('com.llfbandit.record/messages'),
      (call) async => call.method == 'hasPermission' ? false : null,
    );
    client = _FakeClient();
  });

  Future<AppController> start({AppSettings settings = const AppSettings(voiceMode: 'realtime', liveProvider: 'mock')}) async {
    final app = AppController(
      sidecarFactory: (_, _) => client,
      dataDir: 'C:/dive-data',
      environment: const {},
      settings: settings,
      keepAwake: _NoopKeepAwake(),
    );
    await app.init();
    app.sidecarAlive = true;
    return app;
  }

  Future<void> listen(Future<void> session) => session.then((_) {}, onError: (Object _) {});

  Future<void> type(AppController app) async {
    await app.stopLive();
    await listen(app.sendLiveText('ciao'));
  }

  const recent = {'saveTranscript': true, 'continueRecent': true};

  test('sessions save what is said and continue the recent one', () async {
    final app = await start();
    await type(app);
    expect(_asked(client), recent);
  });

  test('a new conversation starts empty, the one after continues it', () async {
    final app = await start();
    await listen(app.startConversation());
    expect(_asked(client), {'saveTranscript': true});
    await type(app);
    expect(_asked(client), recent);
  });

  test('a picked session is continued once', () async {
    final app = await start();
    await listen(app.startConversation(continueRunId: 'live-1'));
    expect(_asked(client), {'saveTranscript': true, 'continueRunId': 'live-1'});
    await type(app);
    expect(_asked(client), recent);
  });

  test('the choice holds until a session really opens', () async {
    final app = await start();
    client.state = LiveState.connecting;
    await listen(app.startConversation());
    await type(app);
    expect(_asked(client), {'saveTranscript': true});

    await listen(app.startConversation(continueRunId: 'live-1'));
    client.failure = SidecarException('run not found');
    await type(app);
    expect(_asked(client)['continueRunId'], 'live-1');
    // The run is gone: do not ask for it again.
    await type(app);
    expect(_asked(client), recent);
  });

  test('Agent mode needs no provider and continues conversations the same way', () async {
    final app = await start(settings: const AppSettings(fileSearch: true));
    await listen(app.startConversation(continueRunId: 'agent-1'));
    expect(app.liveAgentMode, isTrue);
    expect(client.started.last, {
      'planner': 'minimax',
      'model': 'MiniMax-M4',
      'fileSearch': true,
      'saveTranscript': true,
      'continueRunId': 'agent-1',
    });
    await type(app);
    expect(_asked(client), recent);
    expect(client.agentTexts, ['ciao']);
  });

  test('another agent provider does not get the recent conversation', () async {
    final app = await start(settings: const AppSettings());
    await type(app);
    expect(_asked(client), recent);
    await app.stopLive();
    await app.saveSettings(app.settings.copyWith(agentProvider: 'deepseek'));
    await type(app);
    expect(client.started.last['planner'], 'deepseek');
    expect(client.started.last['model'], 'deepseek-flash');
    expect(_asked(client), {'saveTranscript': true});
    await type(app);
    expect(_asked(client), recent);
  });

  test('switched off, nothing is saved or continued unless picked', () async {
    final app = await start(settings: const AppSettings(voiceMode: 'realtime', liveProvider: 'mock', rememberConversations: false));
    await type(app);
    expect(_asked(client), isEmpty);
    await listen(app.startConversation(continueRunId: 'live-1'));
    expect(_asked(client), {'continueRunId': 'live-1'});
  });
}
