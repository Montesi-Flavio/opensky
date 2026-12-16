import 'dart:async';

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

class _FakeHost implements OnboardingHost {
  _FakeHost(this.app);

  @override
  final AppController app;
  final signals = StreamController<OnboardingSignal>.broadcast(sync: true);
  final saves = <(AppSettings, SecretUpdate?)>[];
  final previews = <String>[];
  bool finished = false;
  bool closed = false;

  @override
  Stream<OnboardingSignal> get onboardingSignals => signals.stream;

  @override
  Future<void> saveSettings(
    AppSettings next, {
    SecretUpdate? secret,
    void Function(String stage, [String? message])? onProgress,
  }) async {
    saves.add((next, secret));
    app.settings = next;
    onProgress?.call('ready');
  }

  @override
  Future<PreviewStartResult> startDryRunPreview(String text) async {
    previews.add(text);
    return const PreviewStartResult(previewId: 'preview-1', accepted: true);
  }

  @override
  void finishOnboarding() => finished = true;

  @override
  void closeOnboarding() => closed = true;
}

void main() {
  late _FakeHost host;

  setUp(() {
    host = _FakeHost(AppController(
      sidecarFactory: (args, _) => SidecarClient(binaryPath: 'missing', args: args),
      dataDir: 'C:/dive-data',
      environment: const {},
      keepAwake: _NoopKeepAwake(),
    ));
  });

  tearDown(() => host.signals.close());

  Future<void> pumpGuide(WidgetTester tester) async {
    tester.view.physicalSize = const Size(520, 760);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(
      theme: buildDiveTheme(),
      home: Scaffold(body: OnboardingPage(host: host, microphoneCheck: () async => null)),
    ));
  }

  Future<void> tapKey(WidgetTester tester, String key) async {
    await tester.ensureVisible(find.byKey(ValueKey(key)));
    await tester.tap(find.byKey(ValueKey(key)));
    await tester.pump();
  }

  testWidgets('walks from model setup to Finish', (tester) async {
    await pumpGuide(tester);
    expect(find.text('Step 1 of 5'), findsOneWidget);
    expect(find.text('OpenAI-compatible'), findsOneWidget, reason: 'mock is replaced by a real protocol');

    // A remote endpoint needs a model and a key.
    await tapKey(tester, 'model-continue');
    expect(find.text('Model is required.'), findsOneWidget);
    await tester.enterText(find.byKey(const ValueKey('onboarding-baseUrl')), 'https://api.example.com/v1');
    await tester.enterText(find.byKey(const ValueKey('onboarding-model')), 'model-a');
    await tapKey(tester, 'model-continue');
    expect(find.text('Enter an API key to continue.'), findsOneWidget);

    await tester.enterText(find.byKey(const ValueKey('onboarding-apiKey')), 'sk-onboarding');
    await tapKey(tester, 'model-continue');
    await tester.pump();
    final (settings, secret) = host.saves.single;
    expect(settings.provider, 'openai-compatible');
    expect(settings.model, 'model-a');
    expect(secret?.apiKey, 'sk-onboarding');

    // Environment: no sidecar here, so the runtime check fails after its wait.
    expect(find.text('Step 2 of 5'), findsOneWidget);
    await tester.pump(const Duration(seconds: 9));
    expect(find.text('Microphone is available'), findsOneWidget);
    expect(find.text('sidecar is not available'), findsWidgets);
    await tapKey(tester, 'environment-continue');

    // Voice: skip with text only.
    expect(find.text('Step 3 of 5'), findsOneWidget);
    await tapKey(tester, 'use-text-only');

    // Safety: pick a policy and run a dry run.
    expect(find.text('Step 4 of 5'), findsOneWidget);
    await tapKey(tester, 'policy-auto');
    await tapKey(tester, 'run-dry-run');
    expect(host.previews.single, dryRunPrompt);
    expect(find.text('Planning dry run…'), findsOneWidget);
    host.signals
      ..add(const OnboardingPreviewEvent(PreviewEvent(
        previewId: 'preview-1',
        event: RunEvent({
          'type': 'tool_call',
          'toolCallId': 't1',
          'name': 'click',
          'input': {'x': 10, 'y': 20},
          'planned': true,
        }),
      )))
      ..add(const OnboardingPreviewEnd(PreviewEnd(previewId: 'preview-1', plannedCount: 1)));
    await tester.pump();
    expect(find.text('1. Would click'), findsOneWidget);
    expect(find.textContaining('Planned 1 step. Nothing was clicked or typed.'), findsOneWidget);
    expect(find.text('Run dry run again'), findsOneWidget);
    await tapKey(tester, 'safety-continue');

    // Done: Finish saves onboardingComplete with the chosen policy.
    expect(find.text('Ready to dive'), findsOneWidget);
    expect(find.text('Text input only'), findsOneWidget);
    await tapKey(tester, 'finish-onboarding');
    await tester.pump();
    final (last, _) = host.saves.last;
    expect(last.onboardingComplete, isTrue);
    expect(last.policy, 'auto');
    expect(host.finished, isTrue);
  });

  testWidgets('a local endpoint needs no API key', (tester) async {
    await pumpGuide(tester);
    await tester.enterText(find.byKey(const ValueKey('onboarding-baseUrl')), 'http://127.0.0.1:11434/v1');
    await tester.enterText(find.byKey(const ValueKey('onboarding-model')), 'llama');
    await tapKey(tester, 'model-continue');
    await tester.pump();
    expect(host.saves.single.$2, isNull);
    expect(find.text('Step 2 of 5'), findsOneWidget);
    await tester.pump(const Duration(seconds: 9));
  });

  testWidgets('voice step shows the transcript and push-to-talk is routed here', (tester) async {
    await pumpGuide(tester);
    final state = tester.state<OnboardingPageState>(find.byType(OnboardingPage));
    expect(state.step, 0);
    await tester.enterText(find.byKey(const ValueKey('onboarding-baseUrl')), 'http://localhost:8080/v1');
    await tester.enterText(find.byKey(const ValueKey('onboarding-model')), 'm');
    await tapKey(tester, 'model-continue');
    await tester.pump(const Duration(seconds: 9));
    await tapKey(tester, 'environment-continue');

    expect(find.text('Hold to talk'), findsOneWidget);
    host.signals.add(const OnboardingTranscript('Ready', durationMs: 1200, processingMs: 340));
    await tester.pump();
    expect(find.text('“Ready”'), findsOneWidget);
    expect(find.text('1.2s audio · 340ms processing'), findsOneWidget);
    await tapKey(tester, 'voice-continue');
    expect(find.text('Step 4 of 5'), findsOneWidget);
  });
}
