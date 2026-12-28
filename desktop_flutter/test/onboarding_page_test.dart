import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/app_controller.dart';
import 'package:icode_dive_desktop/src/keep_awake.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/onboarding/onboarding_host.dart';
import 'package:icode_dive_desktop/src/onboarding/onboarding_page.dart';
import 'package:icode_dive_desktop/src/settings.dart';
import 'package:icode_dive_desktop/src/sidecar_client.dart';
import 'package:icode_dive_desktop/src/theme.dart';
import 'package:material_ui/material_ui.dart';

class _NoopKeepAwake extends KeepAwake {
  @override
  void set(bool active) {}
}

const _providers = [
  LiveProviderInfo(
    id: 'mock',
    name: 'Mock Live',
    models: [LiveModelInfo(id: 'mock-live', isDefault: true)],
    capabilities: LiveCapabilities({'audioOut': true, 'videoMode': 'none'}),
  ),
  LiveProviderInfo(
    id: 'qwen',
    name: 'Qwen-Omni-Realtime',
    models: [
      LiveModelInfo(id: 'qwen-omni-turbo-realtime'),
      LiveModelInfo(id: 'qwen3-omni-flash-realtime', isDefault: true),
    ],
    capabilities: LiveCapabilities({'audioOut': true, 'videoMode': 'image_items'}),
    consoleUrl: 'https://bailian.console.aliyun.com/',
    docsUrl: 'https://help.aliyun.com/qwen-omni-realtime',
  ),
  LiveProviderInfo(
    id: 'gemini',
    name: 'Gemini Live',
    models: [LiveModelInfo(id: 'gemini-live-2.5-flash', isDefault: true)],
    capabilities: LiveCapabilities({'audioOut': true, 'videoMode': 'frames'}),
    consoleUrl: 'https://aistudio.google.com/apikey',
  ),
];

class _FakeClient extends SidecarClient {
  _FakeClient() : super(binaryPath: 'missing', args: const []);

  @override
  Future<ConfigView> getConfig() async => const ConfigView(version: 'test', bridge: 'mock');
}

/// An AppController without a sidecar process: providers, the runtime ping
/// and config come from the test.
class _FakeApp extends AppController {
  _FakeApp()
      : super(
          sidecarFactory: (args, _) => SidecarClient(binaryPath: 'missing', args: args),
          dataDir: 'C:/dive-data',
          environment: const {},
          keepAwake: _NoopKeepAwake(),
        );

  List<LiveProviderInfo>? providers = _providers;
  bool runtimeUp = true;
  final configuredKeys = <ApiKeyKind>{};
  final client = _FakeClient();

  void comeOnline() {
    sidecarAlive = true;
    notifyListeners();
  }

  @override
  Future<List<LiveProviderInfo>> listLiveProviders() async {
    final list = providers;
    if (list == null) throw SidecarException('sidecar is not available');
    return list;
  }

  @override
  Future<void> waitForRuntime({Duration timeout = const Duration(seconds: 8)}) async {
    if (!runtimeUp) throw SidecarException('runtime did not respond');
  }

  @override
  int? get sidecarPid => 4242;

  @override
  SidecarClient requireClient() => client;

  @override
  SettingsSnapshot get settingsSnapshot =>
      SettingsSnapshot(
        settings: settings,
        configuredKeys: {...configuredKeys},
        dataDir: dataDir,
      );
}

class _FakeHost implements OnboardingHost {
  _FakeHost(this.app);

  @override
  final _FakeApp app;
  final saves = <(AppSettings, SecretUpdate?)>[];
  bool finished = false;
  bool closed = false;

  @override
  Future<void> saveSettings(
    AppSettings next, {
    SecretUpdate? secret,
    void Function(String stage, [String? message])? onProgress,
  }) async {
    saves.add((next, secret));
    app.settings = next;
    app.configuredKeys.addAll(secret?.keys.keys ?? const []);
    onProgress?.call('ready');
  }

  @override
  void finishOnboarding() => finished = true;

  @override
  void closeOnboarding() => closed = true;
}

void main() {
  late _FakeHost host;
  late List<String> opened;

  setUp(() {
    host = _FakeHost(_FakeApp());
    opened = [];
  });

  /// Opens the guide; with [realtime] it is a step further, in Realtime mode.
  Future<void> pumpGuide(WidgetTester tester, {bool realtime = true}) async {
    tester.view.physicalSize = const Size(520, 760);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(
      theme: buildDiveTheme(),
      home: Scaffold(
        body: OnboardingPage(
          host: host,
          microphoneCheck: () async => null,
          openExternal: (url) async => opened.add(url),
        ),
      ),
    ));
    await tester.pump(); // providers load
    if (realtime && !host.app.settings.agentMode) return;
    if (realtime) {
      await tester.ensureVisible(find.byKey(const ValueKey('mode-realtime')));
      await tester.tap(find.byKey(const ValueKey('mode-realtime')));
      await tester.pump();
    }
  }

  /// Lets the environment checks (runtime, config, microphone) finish.
  Future<void> settleChecks(WidgetTester tester) async {
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 10));
    }
  }

  Future<void> tapKey(WidgetTester tester, String key) async {
    await tester.ensureVisible(find.byKey(ValueKey(key)));
    await tester.pump();
    await tester.tap(find.byKey(ValueKey(key)));
    await tester.pump();
  }

  testWidgets('walks from Qwen setup to Finish', (tester) async {
    await pumpGuide(tester);
    expect(find.text('Step 1 of 4'), findsOneWidget);
    expect(find.text('Alibaba Cloud · API key + Workspace ID'), findsOneWidget);
    expect(find.text('Built-in offline test provider · no key needed'), findsOneWidget);
    // Mock is listed last.
    expect(
      tester.getTopLeft(find.byKey(const ValueKey('provider-mock'))).dy,
      greaterThan(tester.getTopLeft(find.byKey(const ValueKey('provider-gemini'))).dy),
    );
    // The first real provider is picked: Qwen asks for a workspace and region.
    expect(find.byKey(const ValueKey('onboarding-liveWorkspaceId')), findsOneWidget);
    expect(find.text('Beijing (cn-beijing)'), findsOneWidget);

    await tapKey(tester, 'open-console');
    await tapKey(tester, 'open-docs');
    expect(opened, ['https://bailian.console.aliyun.com/', 'https://help.aliyun.com/qwen-omni-realtime']);

    // An API key, then a workspace, are required.
    await tapKey(tester, 'model-continue');
    expect(find.text('Paste your API key to continue.'), findsOneWidget);
    await tester.enterText(find.byKey(const ValueKey('onboarding-apiKey')), 'sk-live');
    await tapKey(tester, 'model-continue');
    expect(find.text('Add your Workspace ID from Bailian (starts with ws-).'), findsOneWidget);

    // A pasted workspace URL keeps only the ws-… id.
    await tester.enterText(
      find.byKey(const ValueKey('onboarding-liveWorkspaceId')),
      'https://bailian.console.aliyun.com/?workspace=ws-abc123#/home',
    );
    await tester.pump();
    expect(find.text('ws-abc123'), findsOneWidget);

    await tapKey(tester, 'model-continue');
    await tester.pump();
    final (settings, secret) = host.saves.single;
    expect(settings.liveProvider, 'qwen');
    expect(settings.liveModel, 'qwen3-omni-flash-realtime');
    expect(settings.liveWorkspaceId, 'ws-abc123');
    expect(settings.liveRegion, 'cn-beijing');
    expect(secret?.keys[ApiKeyKind.live], 'sk-live');

    // Environment checks run on arrival.
    expect(find.text('Step 2 of 4'), findsOneWidget);
    await settleChecks(tester);
    expect(find.text('Sidecar online · pid 4242'), findsOneWidget);
    expect(find.text('Desktop bridge ready (mock)'), findsOneWidget);
    expect(find.text('Microphone is available'), findsOneWidget);
    expect(find.text('Platform: win32 · bridge: mock'), findsOneWidget);
    await tapKey(tester, 'environment-continue');

    // Safety: pick a policy.
    expect(find.text('Step 3 of 4'), findsOneWidget);
    await tapKey(tester, 'policy-auto');
    await tapKey(tester, 'safety-continue');

    // Done: the summary, then Finish saves onboardingComplete.
    expect(find.text('Ready to dive'), findsOneWidget);
    expect(find.text('Qwen-Omni-Realtime · qwen3-omni-flash-realtime'), findsOneWidget);
    expect(find.text('Spoken replies on'), findsOneWidget);
    expect(find.text('Active window shared'), findsOneWidget);
    await tapKey(tester, 'finish-onboarding');
    await tester.pump();
    final (last, lastSecret) = host.saves.last;
    expect(last.onboardingComplete, isTrue);
    expect(last.policy, 'auto');
    expect(lastSecret, isNull);
    expect(host.finished, isTrue);
  });

  testWidgets('Agent mode is the default and needs only the MiniMax key', (tester) async {
    await pumpGuide(tester, realtime: false);
    expect(find.byKey(const ValueKey('provider-qwen')), findsNothing);
    expect(find.textContaining('are sent to the planner'), findsOneWidget);
    await tapKey(tester, 'model-continue');
    expect(find.text('Paste your API key to continue.'), findsOneWidget);
    await tester.ensureVisible(find.byKey(const ValueKey('onboarding-plannerApiKey')));
    await tester.enterText(find.byKey(const ValueKey('onboarding-plannerApiKey')), ' mm-key ');
    await tester.ensureVisible(find.byKey(const ValueKey('onboarding-plannerBaseUrl')));
    await tester.enterText(find.byKey(const ValueKey('onboarding-plannerBaseUrl')), 'https://api.minimax.io/v1');
    await tapKey(tester, 'model-continue');
    await tester.pump();
    final (settings, secret) = host.saves.single;
    expect(settings.voiceMode, 'agent');
    expect(settings.liveProvider, '');
    expect(settings.plannerBaseUrl, 'https://api.minimax.io/v1');
    expect(secret?.keys, {ApiKeyKind.planner: 'mm-key'});
    await settleChecks(tester);
    await tapKey(tester, 'environment-continue');
    await tapKey(tester, 'safety-continue');
    expect(find.text('Agent (MiniMax)'), findsOneWidget);
    expect(find.text('MiniMax-M4 · MiniMax STT/TTS'), findsOneWidget);
    expect(find.text('Active window shared'), findsOneWidget);
  });

  testWidgets('Claude needs its key and those of the voice provider', (tester) async {
    await pumpGuide(tester, realtime: false);
    Future<void> enter(String field, String text) async {
      final finder = find.byKey(ValueKey('onboarding-$field'));
      await tester.ensureVisible(finder);
      await tester.enterText(finder, text);
    }

    // A key typed for a provider that is not used in the end is not saved.
    await tapKey(tester, 'agent-provider-deepseek');
    await enter('deepseekApiKey', 'ds-key');
    await tapKey(tester, 'agent-provider-qwen');
    await enter('qwenApiKey', 'qw-key');
    await enter('liveWorkspaceId', 'https://bailian.console.aliyun.com/?ws=ws-ab12#/x');
    await tester.pump();
    await tapKey(tester, 'agent-provider-claude');
    expect(find.byKey(const ValueKey('onboarding-qwenApiKey')), findsOneWidget, reason: 'Qwen is ready: it speaks');
    await tapKey(tester, 'model-continue');
    expect(find.text('Paste your API key to continue.'), findsOneWidget);
    expect(host.saves, isEmpty);

    await enter('claudeApiKey', 'cl-key');
    await tapKey(tester, 'model-continue');
    await tester.pump();
    final (settings, secret) = host.saves.single;
    expect(settings.agentProvider, 'claude');
    expect(settings.speechProvider, 'qwen');
    expect(settings.liveWorkspaceId, 'ws-ab12');
    expect(secret?.keys, {ApiKeyKind.claude: 'cl-key', ApiKeyKind.qwen: 'qw-key'});
    await settleChecks(tester);
    await tapKey(tester, 'environment-continue');
    await tapKey(tester, 'safety-continue');
    expect(find.text('Agent (Claude)'), findsOneWidget);
    expect(find.text('claude-opus-5-6 · Qwen Audio STT/TTS'), findsOneWidget);
  });

  testWidgets('Qwen in Agent mode asks for a workspace', (tester) async {
    host.app
      ..configuredKeys.add(ApiKeyKind.qwen)
      ..settings = const AppSettings(agentProvider: 'qwen');
    await pumpGuide(tester, realtime: false);
    await tapKey(tester, 'model-continue');
    expect(host.saves, isEmpty);
    expect(find.byKey(const ValueKey('onboarding-error')), findsOneWidget);
  });

  testWidgets('Gemini needs only a key; screen sharing can be turned off', (tester) async {
    await pumpGuide(tester);
    await tapKey(tester, 'provider-gemini');
    expect(find.byKey(const ValueKey('onboarding-liveWorkspaceId')), findsNothing);
    expect(find.byKey(const ValueKey('open-docs')), findsNothing);
    expect(
      find.text('Create an API key in Google AI Studio. No workspace or region is needed.'),
      findsOneWidget,
    );
    expect(find.textContaining('at about 1 FPS'), findsOneWidget);
    await tapKey(tester, 'onboarding-liveVideoEnabled');

    await tester.enterText(find.byKey(const ValueKey('onboarding-apiKey')), 'g-key');
    await tapKey(tester, 'model-continue');
    await tester.pump();
    final (settings, secret) = host.saves.single;
    expect(settings.liveProvider, 'gemini');
    expect(settings.liveModel, 'gemini-live-2.5-flash');
    expect(settings.liveVideoEnabled, isFalse);
    expect(secret?.keys[ApiKeyKind.live], 'g-key');

    await settleChecks(tester);
    await tapKey(tester, 'environment-continue');
    await tapKey(tester, 'safety-continue');
    expect(find.text('Gemini Live · gemini-live-2.5-flash'), findsOneWidget);
    expect(find.text('Screen sharing off'), findsOneWidget);

    // Back returns to the previous step.
    await tapKey(tester, 'onboarding-back');
    expect(find.text('Step 3 of 4'), findsOneWidget);
  });

  testWidgets('the mock provider needs no API key', (tester) async {
    await pumpGuide(tester);
    await tapKey(tester, 'provider-mock');
    expect(find.byKey(const ValueKey('onboarding-apiKey')), findsNothing);
    expect(find.byKey(const ValueKey('onboarding-liveVideoEnabled')), findsNothing);
    expect(
      find.text('Mock Live is built in for offline testing — no credentials or network needed.'),
      findsOneWidget,
    );
    await tapKey(tester, 'model-continue');
    await tester.pump();
    final (settings, secret) = host.saves.single;
    expect(settings.liveProvider, 'mock');
    expect(secret, isNull);
    expect(find.text('Step 2 of 4'), findsOneWidget);
    await settleChecks(tester);
  });

  testWidgets('a saved key is not asked for again', (tester) async {
    host.app
      ..configuredKeys.add(ApiKeyKind.live)
      ..settings = const AppSettings(voiceMode: 'realtime', liveProvider: 'gemini', liveModel: 'gemini-live-2.5-flash');
    await pumpGuide(tester);
    expect(find.text('A key is saved securely on this device. Enter a new key to replace it.'), findsOneWidget);
    await tapKey(tester, 'model-continue');
    await tester.pump();
    expect(host.saves.single.$2, isNull);
    expect(find.text('Step 2 of 4'), findsOneWidget);
    await settleChecks(tester);
  });

  testWidgets('an offline runtime keeps the guide on the model step', (tester) async {
    host.app.runtimeUp = false;
    await pumpGuide(tester);
    await tapKey(tester, 'provider-mock');
    await tapKey(tester, 'model-continue');
    await tester.pump();
    expect(host.saves, hasLength(1));
    expect(find.text('runtime did not respond'), findsOneWidget);
    expect(find.text('Step 1 of 4'), findsOneWidget);
  });

  testWidgets('providers load once the runtime comes up', (tester) async {
    host.app.providers = null;
    await pumpGuide(tester);
    expect(find.text('sidecar is not available'), findsOneWidget);
    expect(find.byKey(const ValueKey('provider-qwen')), findsNothing);

    host.app
      ..providers = _providers
      ..comeOnline();
    await tester.pump();
    await tester.pump();
    expect(find.text('sidecar is not available'), findsNothing);
    expect(find.byKey(const ValueKey('provider-qwen')), findsOneWidget);
  });
}
