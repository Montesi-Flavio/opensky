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

class _NoopKeepAwake extends KeepAwake {
  @override
  void set(bool active) {}
}

void main() {
  late AppController controller;
  late StreamController<ConsoleCommand> commands;
  late List<(String, bool)> confirmed;
  late List<AppSettings> saved;
  late List<SecretUpdate?> secrets;

  setUp(() {
    controller = AppController(
      sidecarFactory: (args, _) => SidecarClient(binaryPath: 'missing', args: args),
      dataDir: 'C:/dive-data',
      environment: const {},
      keepAwake: _NoopKeepAwake(),
    );
    commands = StreamController<ConsoleCommand>.broadcast(sync: true);
    confirmed = [];
    saved = [];
    secrets = [];
  });

  tearDown(() => commands.close());

  Future<void> pumpConsole(WidgetTester tester) async {
    tester.view.physicalSize = const Size(1280, 860);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(
      theme: buildDiveTheme(),
      home: Scaffold(
        body: ConsolePage(
          app: controller,
          commands: commands.stream,
          confirm: (id, allow) async => confirmed.add((id, allow)),
          saveSettings: (next, secret, onProgress) async {
            saved.add(next);
            secrets.add(secret);
            onProgress('ready');
          },
          openDataFolder: () async {},
        ),
      ),
    ));
    await tester.pump();
  }

  testWidgets('shows the empty Console before the sidecar connects', (tester) async {
    await pumpConsole(tester);

    expect(find.text('No task selected'), findsOneWidget);
    expect(find.text('Runtime offline'), findsOneWidget);
    expect(find.text('Settings'), findsOneWidget);
    // Without a sidecar the run list cannot load.
    expect(find.text('Retry'), findsOneWidget);
  });

  testWidgets('a task started from the Dive Bar opens live, with plan and approvals', (tester) async {
    await pumpConsole(tester);
    controller
      ..activeTaskId = 't1'
      ..taskPrompt = 'Open Notepad';
    commands.add(const ConsoleTaskStarted('t1', 'Open Notepad'));
    await tester.pump();

    controller
      ..handleEvent(const RunEvent({'type': 'state', 'state': 'executing', 'taskId': 't1'}))
      ..handleEvent(const RunEvent({
        'type': 'plan_updated',
        'taskId': 't1',
        'items': ['Open Notepad', 'Type hello'],
      }))
      ..handleEvent(const RunEvent({
        'type': 'approval_request',
        'taskId': 't1',
        'requestId': 'r1',
        'name': 'click',
        'reason': 'side effect',
        'input': {'x': 10, 'y': 20},
      }));
    await tester.pump();

    // Offline, the sidebar shows the run-list error instead of the Current group.
    expect(find.text('Retry'), findsOneWidget);
    expect(find.text('EXECUTING'), findsOneWidget);
    expect(find.text('Type hello'), findsOneWidget);
    expect(find.text('REVIEW REQUIRED'), findsOneWidget);
    expect(find.text('Click'), findsWidgets);

    await tester.tap(find.text('Allow'));
    await tester.pump();
    expect(confirmed, [('r1', true)]);

    controller
      ..handleEvent(const RunEvent({'type': 'approval_resolved', 'taskId': 't1', 'requestId': 'r1', 'allowed': true}))
      ..handleEvent(const RunEvent({'type': 'run_end', 'taskId': 't1', 'finishReason': 'done'}));
    await tester.pump();

    expect(find.text('REVIEW REQUIRED'), findsNothing);
    expect(find.text('DONE'), findsOneWidget);
    expect(controller.isRunning, isFalse);
    await tester.pump(const Duration(milliseconds: 300));
  });

  testWidgets('settings tracks unsaved groups and saves through the shell', (tester) async {
    await pumpConsole(tester);
    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump();

    expect(find.text('← Back to tasks'), findsOneWidget);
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
    expect(find.text('← Back to tasks'), findsNothing);
  });

  testWidgets('the API key is entered, never shown back, and saved as a secret update', (tester) async {
    await pumpConsole(tester);
    commands.add(const ConsoleNavigate(ConsoleSection.settings));
    await tester.pump();
    await tester.tap(find.text('Model & Protocol'));
    await tester.pump();

    expect(find.text('Not configured'), findsOneWidget);
    expect(find.text('Anthropic version'), findsNothing, reason: 'only for anthropic-compatible');
    expect(find.text('Select protocol'), findsOneWidget, reason: 'mock is not offered');

    await tester.enterText(find.byKey(const ValueKey('setting-apiKey')), '  sk-test  ');
    await tester.pump();
    await tester.pump();
    expect(find.text('Unsaved changes'), findsOneWidget);
    final field = tester.widget<TextField>(find.byKey(const ValueKey('setting-apiKey')));
    expect(field.obscureText, isTrue);

    await tester.tap(find.text('Save changes'));
    await tester.pump();
    expect(secrets.single?.apiKey, 'sk-test');
    expect(secrets.single?.clear, isFalse);
    expect(find.text('sk-test'), findsNothing, reason: 'the field is cleared after saving');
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

  testWidgets('keeps only the latest 200 timeline entries', (tester) async {
    for (var i = 0; i < 250; i++) {
      controller.handleEvent(RunEvent({'type': 'guard', 'reason': 'r$i'}));
    }
    expect(controller.timeline, hasLength(AppController.maxTimelineEntries));
    expect(controller.timeline.first.event.reason, 'r50');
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

  test('bar state survives a JSON round trip', () {
    const state = BarState(
      phase: BarPhase.reviewing,
      sidecarAlive: true,
      sidecarMessage: 'ready',
      voiceState: 'idle',
      approval: BarApproval(requestId: 'r1', name: 'click', action: 'Click', reason: 'side effect'),
    );
    final copy = BarState.fromJson(state.toJson());
    expect(copy.phase, BarPhase.reviewing);
    expect(copy.approval?.requestId, 'r1');
    expect(copy.approval?.action, 'Click');
  });
}
