import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/app_controller.dart';
import 'package:icode_dive_desktop/src/keep_awake.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/sidecar_client.dart';
import 'package:icode_dive_desktop/src/theme.dart';
import 'package:icode_dive_desktop/src/ui/home_page.dart';
import 'package:material_ui/material_ui.dart';

class _NoopKeepAwake extends KeepAwake {
  @override
  void set(bool active) {}
}

void main() {
  late AppController controller;

  setUp(() {
    controller = AppController(
      sidecarFactory: (args) => SidecarClient(binaryPath: 'missing', args: args),
      dataDir: 'C:/dive-data',
      environment: const {},
      keepAwake: _NoopKeepAwake(),
    );
  });

  Future<void> pumpHome(WidgetTester tester) async {
    tester.view.physicalSize = const Size(1280, 860);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(
      theme: buildDiveTheme(),
      home: HomePage(controller: controller),
    ));
  }

  testWidgets('shows the empty shell before the sidecar connects', (tester) async {
    await pumpHome(tester);

    expect(find.text('iCode Dive'), findsOneWidget);
    expect(find.text('Hold to talk'), findsOneWidget);
    expect(find.text('Run'), findsOneWidget);
    expect(find.text('Stop'), findsOneWidget);
    expect(find.text('waiting for sidecar config…'), findsOneWidget);
    expect(find.text('No observation frame yet.'), findsOneWidget);
    expect(find.textContaining('Ensure the sidecar binary exists'), findsOneWidget);
    expect(find.text('History'), findsOneWidget);
    expect(find.text('Settings'), findsOneWidget);
    expect(find.text('Check model'), findsOneWidget);
  });

  testWidgets('settings dialog shows the saved settings and validates them', (tester) async {
    await pumpHome(tester);
    await tester.tap(find.text('Settings'));
    await tester.pumpAndSettle();

    expect(find.text('MODEL'), findsOneWidget);
    expect(find.text('VOICE / SPEECH-TO-TEXT'), findsOneWidget);
    expect(find.text('BEHAVIOR'), findsOneWidget);
    expect(find.text('Save & restart sidecar'), findsOneWidget);
    expect(find.text('Local whisper: not installed (run sidecar/scripts/fetch-whisper.mjs)'), findsOneWidget);

    // An empty API key env name is rejected before anything is saved.
    final apiKeyField = find.widgetWithText(TextField, 'ICODE_DIVE_API_KEY');
    await tester.enterText(apiKeyField, '');
    await tester.ensureVisible(find.text('Save & restart sidecar'));
    await tester.tap(find.text('Save & restart sidecar'));
    await tester.pumpAndSettle();
    expect(find.text('apiKeyEnv must not be empty'), findsOneWidget);

    await tester.ensureVisible(find.text('Cancel'));
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(find.text('MODEL'), findsNothing);
  });

  testWidgets('renders plan, timeline and approval events', (tester) async {
    await pumpHome(tester);

    controller
      ..handleEvent(const RunEvent({'type': 'state', 'state': 'executing'}))
      ..handleEvent(const RunEvent({
        'type': 'plan_updated',
        'items': ['Open Notepad', 'Type hello'],
      }))
      ..handleEvent(const RunEvent({
        'type': 'approval_request',
        'requestId': 'r1',
        'name': 'click',
        'reason': 'side effect',
        'input': {'x': 10, 'y': 20},
      }));
    await tester.pump();

    expect(find.text('EXECUTING'), findsOneWidget);
    expect(find.text('Open Notepad'), findsOneWidget);
    expect(find.text('2 steps'), findsOneWidget);
    expect(find.text('3 events'), findsOneWidget);
    expect(find.text('REVIEW REQUIRED'), findsOneWidget);
    expect(find.text('Allow'), findsOneWidget);

    controller
      ..handleEvent(const RunEvent({'type': 'approval_resolved', 'requestId': 'r1', 'allowed': true}))
      ..handleEvent(const RunEvent({'type': 'run_end', 'finishReason': 'done'}));
    await tester.pump();

    expect(find.text('REVIEW REQUIRED'), findsNothing);
    expect(find.text('DONE'), findsOneWidget);
    expect(controller.isRunning, isFalse);
  });

  testWidgets('keeps only the latest 200 timeline entries', (tester) async {
    for (var i = 0; i < 250; i++) {
      controller.handleEvent(RunEvent({'type': 'guard', 'reason': 'r$i'}));
    }
    expect(controller.timeline, hasLength(AppController.maxTimelineEntries));
    expect(controller.timeline.first.event.reason, 'r50');
  });

  testWidgets('rejects frames outside the data directory', (tester) async {
    controller.handleEvent(const RunEvent({'type': 'frame', 'frameId': 'f1', 'path': 'C:/elsewhere/f1.jpg'}));
    expect(controller.latestFrameFile, isNull);
    controller.handleEvent(const RunEvent({'type': 'frame', 'frameId': 'f2', 'path': 'C:/dive-data/runs/f2.jpg'}));
    expect(controller.latestFrameFile?.path, 'C:/dive-data/runs/f2.jpg');
  });
}
