import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/app_controller.dart';
import 'package:icode_dive_desktop/src/console/console_page.dart';
import 'package:icode_dive_desktop/src/console/task_detail.dart';
import 'package:icode_dive_desktop/src/keep_awake.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/run_model.dart';
import 'package:icode_dive_desktop/src/settings.dart';
import 'package:icode_dive_desktop/src/shell/protocol.dart';
import 'package:icode_dive_desktop/src/shell/shell_controller.dart';
import 'package:icode_dive_desktop/src/sidecar_client.dart';
import 'package:icode_dive_desktop/src/task_log.dart';
import 'package:icode_dive_desktop/src/theme.dart';
import 'package:material_ui/material_ui.dart';
import 'package:record/record.dart' show InputDevice;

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
    id: 'gemini',
    name: 'Gemini Live',
    models: [LiveModelInfo(id: 'gemini-live-2.5-flash', isDefault: true)],
    capabilities: LiveCapabilities({'audioOut': true, 'videoMode': 'frames'}),
    consoleUrl: 'https://aistudio.google.com/apikey',
  ),
];

final _micRequests = <bool>[];

Future<List<InputDevice>> _fakeMics({bool requestAccess = false}) async {
  _micRequests.add(requestAccess);
  return const [
    InputDevice(id: 'usb-1', label: 'USB Mic'),
    InputDevice(id: 'array-2', label: ''),
  ];
}

/// An AppController whose runtime is "online" without spawning a sidecar.
class _OnlineApp extends AppController {
  _OnlineApp({super.settings})
      : super(
          sidecarFactory: (args, _) => SidecarClient(binaryPath: 'missing', args: args),
          dataDir: 'C:/dive-data',
          environment: const {},
          keepAwake: _NoopKeepAwake(),
          inputDevices: _fakeMics,
        ) {
    sidecarAlive = true;
  }

  /// Pretends a realtime session is running.
  bool listening = false;
  int stops = 0;

  @override
  bool get liveActive => listening || super.liveActive;

  @override
  Future<void> stopLive() async {
    stops++;
    listening = false;
  }

  @override
  Future<List<LiveProviderInfo>> listLiveProviders() async => _providers;

  List<RunMeta> runs = const [];

  @override
  Future<List<RunMeta>> listRuns({int limit = 100}) async => runs;

  @override
  Future<RunDetail> getRun(String runId) async => RunDetail(
        meta: RunMeta({'runId': runId, 'text': 'ciao'}),
        events: const [
          RunEvent({'type': 'user_text', 'text': 'ciao'}),
          RunEvent({'type': 'assistant_text', 'text': 'Come posso aiutarti?'}),
        ],
      );
}

void main() {
  late AppController controller;
  late StreamController<ConsoleCommand> commands;
  late List<AppSettings> saved;
  late List<SecretUpdate?> secrets;
  late List<String> continued;

  setUp(() {
    controller = AppController(
      sidecarFactory: (args, _) => SidecarClient(binaryPath: 'missing', args: args),
      dataDir: 'C:/dive-data',
      environment: const {},
      keepAwake: _NoopKeepAwake(),
    );
    commands = StreamController<ConsoleCommand>.broadcast(sync: true);
    saved = [];
    secrets = [];
    continued = [];
  });

  tearDown(() => commands.close());

  Future<void> pumpConsole(WidgetTester tester, {Future<String?> Function(String title)? exportLogs}) async {
    tester.view.physicalSize = const Size(1280, 860);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(
      theme: buildDiveTheme(),
      home: Scaffold(
        body: ConsolePage(
          app: controller,
          commands: commands.stream,
          saveSettings: (next, secret, onProgress) async {
            saved.add(next);
            secrets.add(secret);
            onProgress('ready');
          },
          openDataFolder: () async {},
          exportLogs: exportLogs,
          continueConversation: continued.add,
        ),
      ),
    ));
    await tester.pump();
  }

  testWidgets('opening Settings stops listening, opening History does not', (tester) async {
    final app = _OnlineApp()..listening = true;
    controller = app;
    await pumpConsole(tester);
    commands.add(const ConsoleNavigate(ConsoleSection.history));
    await tester.pump(const Duration(milliseconds: 400));
    expect(app.stops, 0);

    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump(const Duration(milliseconds: 400));
    expect(app.stops, 1);

    // Nothing to stop the second time.
    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump(const Duration(milliseconds: 400));
    expect(app.stops, 1);
  });

  testWidgets('Continue carries on the selected session', (tester) async {
    controller = _OnlineApp()..runs = const [RunMeta({'runId': 'live-1', 'text': 'ciao'})];
    await pumpConsole(tester);
    await tester.pump();
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('continue-conversation')));
    await tester.pump();
    expect(continued, ['live-1']);
  });

  testWidgets('shows the empty Console before the sidecar connects', (tester) async {
    await pumpConsole(tester);

    expect(find.text('No sessions yet'), findsOneWidget);
    expect(find.text('Runtime offline'), findsOneWidget);
    expect(find.text('Settings'), findsOneWidget);
    // Without a sidecar the session list cannot load.
    expect(find.text('Retry'), findsOneWidget);
  });

  testWidgets('an online runtime with no saved sessions shows the realtime hint', (tester) async {
    controller = _OnlineApp();
    await pumpConsole(tester);
    await tester.pump();

    expect(find.text('Runtime online'), findsOneWidget);
    expect(find.text('No saved sessions yet. Start one from the Dive Bar.'), findsOneWidget);
    expect(find.text('Retry'), findsNothing);
  });

  testWidgets('settings tracks unsaved groups and saves through the shell', (tester) async {
    await pumpConsole(tester);
    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump();

    expect(find.text('← Back to sessions'), findsOneWidget);
    expect(find.text('Changes are saved. Saving restarts the sidecar.'), findsOneWidget);

    await tester.tap(find.text('Privacy & Logs'));
    await tester.pump();
    expect(find.text('Exclude iCode Dive windows from screen capture'), findsOneWidget);

    await tester.tap(find.text('Exclude iCode Dive windows from screen capture'));
    await tester.pump();
    await tester.pump();
    expect(find.text('Unsaved changes'), findsOneWidget);
    expect(find.byTooltip('Unsaved changes in this section'), findsOneWidget);

    await tester.tap(find.text('Save changes'));
    await tester.pump();
    expect(saved.single.contentProtection, isFalse);
    expect(find.text('Saved · runtime restarted'), findsOneWidget);

    // Esc leaves Settings.
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pump();
    expect(find.text('← Back to sessions'), findsNothing);
  });

  testWidgets('Export logs saves the bundle and shows where', (tester) async {
    final titles = <String>[];
    final pending = Completer<String?>();
    await pumpConsole(tester, exportLogs: (title) {
      titles.add(title);
      return pending.future;
    });
    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump();
    await tester.tap(find.text('Privacy & Logs'));
    await tester.pump();
    expect(find.textContaining('Bundles sidecar.log'), findsOneWidget);

    final button = find.byKey(const ValueKey('export-logs'));
    await tester.ensureVisible(button);
    await tester.tap(button);
    await tester.pump();
    expect(titles, ['Export iCode Dive logs']);
    await tester.tap(button);
    await tester.pump();
    expect(titles, hasLength(1), reason: 'disabled while the dialog is open');

    pending.complete(r'C:\Users\me\Documents\dive.log');
    await tester.pump();
    await tester.pump();
    expect(find.text(r'Logs saved to C:\Users\me\Documents\dive.log'), findsOneWidget);
  });

  testWidgets('the live API key is entered, never shown back, and saved as a secret update', (tester) async {
    controller = _OnlineApp();
    await pumpConsole(tester);
    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump();
    await tester.pump();

    expect(find.byKey(const ValueKey('setting-plannerApiKey')), findsOneWidget);
    expect(find.byKey(const ValueKey('setting-liveProvider-mock')), findsNothing, reason: 'Agent mode');
    await tester.tap(find.byKey(const ValueKey('setting-voiceMode-realtime')));
    await tester.pump();
    expect(find.byKey(const ValueKey('setting-plannerApiKey')), findsNothing);
    expect(find.byKey(const ValueKey('setting-liveProvider-mock')), findsOneWidget);
    // Realtime mode picks the first real provider.
    expect(find.byKey(const ValueKey('setting-liveApiKey')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('setting-liveProvider-gemini')));
    await tester.pump();
    expect(find.text('Not configured yet'), findsOneWidget);
    expect(find.text('Paste your API key below to continue.'), findsOneWidget);
    expect(find.byKey(const ValueKey('setting-liveWorkspaceId')), findsNothing,
        reason: 'only Qwen needs a workspace');

    await tester.enterText(find.byKey(const ValueKey('setting-liveApiKey')), '  sk-test  ');
    await tester.pump();
    await tester.pump();
    expect(find.text('Unsaved changes'), findsOneWidget);
    final field = tester.widget<TextField>(find.byKey(const ValueKey('setting-liveApiKey')));
    expect(field.obscureText, isTrue);

    await tester.ensureVisible(find.text('Save changes'));
    await tester.tap(find.text('Save changes'));
    await tester.pump();
    expect(saved.single.liveProvider, 'gemini');
    expect(saved.single.liveModel, 'gemini-live-2.5-flash');
    expect(secrets.single?.keys, {ApiKeyKind.live: 'sk-test'});
    expect(secrets.single?.clear, isEmpty);
    expect(saved.single.voiceMode, 'realtime');
    expect(find.text('sk-test'), findsNothing, reason: 'the field is cleared after saving');
  });

  testWidgets('Agent mode saves the MiniMax key, endpoint, model and voice', (tester) async {
    controller = _OnlineApp();
    await pumpConsole(tester);
    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump();
    await tester.pump();

    expect(find.textContaining('are sent to the planner'), findsOneWidget);
    Future<void> enter(String field, String text) async {
      final finder = find.byKey(ValueKey('setting-$field'));
      await tester.ensureVisible(finder);
      await tester.enterText(finder, text);
      await tester.pump();
    }

    await enter('plannerApiKey', ' mm-key ');
    expect(tester.widget<TextField>(find.byKey(const ValueKey('setting-plannerApiKey'))).obscureText, isTrue);
    await enter('plannerBaseUrl', 'https://api.minimax.io/v1');
    await enter('plannerModel', 'MiniMax-M5');
    await enter('ttsVoice', 'Italian_Narrator');
    await tester.pump();
    await tester.tap(find.text('Save changes'));
    await tester.pump();
    expect(saved.single.voiceMode, 'agent');
    expect(saved.single.plannerBaseUrl, 'https://api.minimax.io/v1');
    expect(saved.single.plannerModel, 'MiniMax-M5');
    expect(saved.single.ttsVoice, 'Italian_Narrator');
    expect(secrets.single?.keys, {ApiKeyKind.planner: 'mm-key'});
    expect(find.text('mm-key'), findsNothing);
  });

  testWidgets('each agent provider shows its own fields', (tester) async {
    controller = _OnlineApp();
    await pumpConsole(tester);
    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump();
    await tester.pump();

    Finder field(String name) => find.byKey(ValueKey('setting-$name'));
    Future<void> tap(Finder finder) async {
      await tester.ensureVisible(finder);
      await tester.pump();
      await tester.tap(finder);
      await tester.pumpAndSettle();
    }

    Future<void> enter(String name, String text) async {
      await tester.ensureVisible(field(name));
      await tester.enterText(field(name), text);
      await tester.pump();
    }

    await tap(field('agentProvider-deepseek'));
    expect(field('plannerApiKey'), findsNothing);
    expect(field('deepseekTtsVoice'), findsOneWidget);
    await enter('deepseekApiKey', 'ds-key');

    await tap(field('agentProvider-qwen'));
    expect(field('deepseekApiKey'), findsNothing);
    await enter('qwenTtsVoice', 'voice-x');
    await enter('liveWorkspaceId', 'ws-1');

    await tap(field('agentProvider-claude'));
    expect(field('speechProvider-deepseek'), findsOneWidget, reason: 'the only voice provider with a key');
    expect(field('deepseekApiKey'), findsOneWidget);
    expect(field('deepseekModel'), findsNothing, reason: 'Claude plans');
    expect(find.text('Add your Claude API key to continue.'), findsOneWidget);
    await enter('claudeApiKey', 'cl-key');
    expect(find.text('Ready. Open the Dive Bar and press the mic.'), findsOneWidget);
    await tap(field('claudeEffort-medium'));
    await tap(find.text('xhigh').last);

    await tester.tap(find.text('Save changes'));
    await tester.pump();
    final settings = saved.single;
    expect(settings.agentProvider, 'claude');
    expect(settings.speechProvider, 'deepseek');
    expect(settings.claudeEffort, 'xhigh');
    expect(settings.qwenTtsVoice, 'voice-x');
    expect(settings.liveWorkspaceId, 'ws-1');
    expect(secrets.single?.keys, {ApiKeyKind.deepseek: 'ds-key', ApiKeyKind.claude: 'cl-key'});
  });

  testWidgets('the microphone picker lists input devices and saves the choice', (tester) async {
    _micRequests.clear();
    controller = _OnlineApp(settings: const AppSettings(voiceMode: 'realtime', liveProvider: 'gemini', liveInputDeviceId: 'gone-9'));
    await pumpConsole(tester);
    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump();
    await tester.pump();

    expect(find.text('Microphone'), findsOneWidget);
    expect(find.text('Unavailable microphone (gone-9)'), findsOneWidget,
        reason: 'a saved device that is no longer plugged in stays visible');
    expect(_micRequests, [false]);

    await tester.ensureVisible(find.byKey(const ValueKey('refresh-microphones')));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('refresh-microphones')));
    await tester.pump();
    expect(_micRequests, [false, true], reason: 'Refresh asks for microphone access');

    await tester.tap(find.byKey(const ValueKey('setting-liveInputDeviceId-gone-9')));
    await tester.pumpAndSettle();
    expect(find.text('System default'), findsWidgets);
    expect(find.text('Microphone 2'), findsWidgets, reason: 'unnamed devices get a numbered label');
    await tester.tap(find.text('USB Mic').last);
    await tester.pumpAndSettle();

    await tester.tap(find.text('Save changes'));
    await tester.pump();
    await tester.pump();
    expect(saved.single.liveInputDeviceId, 'usb-1');
  });

  testWidgets('a saved run replays its steps without executing them', (tester) async {
    tester.view.physicalSize = const Size(1280, 860);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(
      theme: buildDiveTheme(),
      home: Scaffold(
        body: TaskDetail(
          header: const TaskDetailHeader(prompt: 'Click OK', status: 'done', statusClass: 'done'),
          events: const [
            TaskDetailEvent(RunEvent({'type': 'tool_call', 'toolCallId': 'a', 'name': 'observe'})),
            TaskDetailEvent(RunEvent({'type': 'tool_result', 'toolCallId': 'a', 'ok': true})),
            TaskDetailEvent(RunEvent({
              'type': 'tool_call',
              'toolCallId': 'b',
              'name': 'click',
              'input': {'x': 500, 'y': 250},
            })),
            TaskDetailEvent(RunEvent({'type': 'tool_result', 'toolCallId': 'b', 'ok': true})),
            TaskDetailEvent(RunEvent({'type': 'run_end', 'finishReason': 'done'})),
          ],
          dataDir: 'C:/dive-data',
          canReplay: true,
        ),
      ),
    ));

    await tester.tap(find.text('Replay dry-run'));
    await tester.pump();
    expect(find.text('Step 1 of 2 · No actions are executed'), findsOneWidget);
    expect(find.text('Replay dry-run'), findsNothing);

    await tester.tap(find.text('Pause'));
    await tester.pump(const Duration(seconds: 2));
    expect(find.text('Step 1 of 2 · No actions are executed'), findsOneWidget, reason: 'paused');
    await tester.tap(find.text('Resume'));
    await tester.pump(const Duration(milliseconds: 950));
    expect(find.text('Step 2 of 2 · No actions are executed'), findsOneWidget);
    await tester.pump(const Duration(milliseconds: 950));
    expect(find.text('Replayed 2 steps. Nothing was clicked or typed.'), findsOneWidget);

    await tester.tap(find.text('Close'));
    await tester.pump();
    expect(find.byKey(const ValueKey('replay-banner')), findsNothing);
  });

  test('dry-run steps are planned, not executed', () {
    final progress = buildRunProgress(const [
      RunEventRecord(RunEvent({
        'type': 'tool_call',
        'toolCallId': 'p1',
        'name': 'click',
        'input': {'x': 10, 'y': 20},
        'planned': true,
        'dryRun': true,
      })),
      RunEventRecord(RunEvent({'type': 'tool_result', 'toolCallId': 'p1', 'ok': false, 'planned': true})),
      RunEventRecord(RunEvent({'type': 'guard', 'reason': 'no_change', 'text': 'screen did not change'})),
      RunEventRecord(RunEvent({'type': 'run_end', 'finishReason': 'done', 'dryRun': true, 'plannedCount': 1})),
    ]);
    final step = progress.steps.single;
    expect(step.status, StepStatus.planned);
    expect(step.title, startsWith('Would '));
    expect(progress.dryRun, isTrue);
    expect(progress.plannedCount, 1);
    expect(progress.notices.single.text, 'no_change · screen did not change');
    expect(describePlannedTool('click', const {'x': 10, 'y': 20}), startsWith('Would click'));
  });

  test('previewFrameForStep falls back to the closest earlier frame', () {
    final progress = buildRunProgress(const [
      RunEventRecord(RunEvent({'type': 'tool_call', 'toolCallId': 'c1', 'name': 'observe'})),
      RunEventRecord(RunEvent({'type': 'frame', 'frameId': 'f1', 'path': 'C:/dive-data/f1.jpg'})),
      RunEventRecord(RunEvent({'type': 'tool_result', 'toolCallId': 'c1'})),
      RunEventRecord(RunEvent({'type': 'tool_call', 'toolCallId': 'c2', 'name': 'click', 'input': {'x': 1, 'y': 2}})),
      RunEventRecord(RunEvent({'type': 'tool_result', 'toolCallId': 'c2'})),
    ]);
    expect(progress.steps, hasLength(2));
    final preview = previewFrameForStep(progress.steps, progress.steps.last.id, progress.frames);
    expect(preview.frame?.path, 'C:/dive-data/f1.jpg');
    expect(preview.fromPrevious, isTrue);
  });

  test('task log and JSONL export', () {
    final progress = buildRunProgress(
      const [
        RunEventRecord(RunEvent({'type': 'plan_updated', 'items': ['Open Notepad']})),
        RunEventRecord(RunEvent({'type': 'run_end', 'finishReason': 'done', 'summary': 'All good'})),
      ],
      prompt: 'Open Notepad',
    );
    final log = buildTaskLog(prompt: 'Open Notepad', status: 'done', progress: progress, runId: 'run-1');
    expect(log, contains('Prompt: Open Notepad'));
    expect(log, contains('Run: run-1'));
    expect(log, contains('  1. Open Notepad'));
    expect(log, contains('Summary: All good'));
    expect(
      buildEventsJsonl(const [RunEvent({'type': 'a'}), RunEvent({'type': 'b'})]),
      '{"type":"a"}\n{"type":"b"}',
    );
  });

  test('describeApprovalAction matches the Dive wording', () {
    expect(describeApprovalAction('click', const {'button': 'right'}), 'Right-click');
    expect(describeApprovalAction('click', const {'count': 2}), 'Double-click');
    expect(describeApprovalAction('type', const {'text': 'hello'}), 'Type "hello"');
    expect(describeApprovalAction('observe', null), 'Look at the screen');
  });
}
