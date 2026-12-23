import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/run_model.dart';
import 'package:icode_dive_desktop/src/i18n/i18n.dart';

RunEventRecord _e(Map<String, dynamic> data, [int? ms]) => RunEventRecord(
      RunEvent({
        ...data,
        if (ms != null) 'timestamp': DateTime.utc(2026, 1, 1, 0, 0, 0, ms).toIso8601String(),
      }),
    );

void main() {
  test('describeToolCall', () {
    expect(describeToolCall('type', {'text': 'hello   world'}, active: false), 'Typed "hello world"');
    expect(describeToolCall('press', {'keys': ['control', 'shift', 'esc']}, active: true),
        'Pressing Ctrl+Shift+Esc…');
    expect(describeToolCall('click', {'count': 2}, active: false), 'Double-clicked');
    expect(describeToolCall('click', '{"button":"right"}', active: false), 'Right-clicked');
    expect(describeToolCall('open_url', {'url': 'https://example.com/a/b?q=1'}, active: false),
        'Opened example.com/a/b');
    expect(describeToolCall('open_url', {'url': 'example.com'}, active: false), 'Opened example.com');
    expect(describeToolCall('open_app', {'path': r'C:\Windows\notepad.exe'}, active: true),
        'Opening notepad.exe…');
    expect(describeToolCall('open_app', {'name': 'DGPresenze'}, active: false), 'Opened DGPresenze');
    expect(describeToolCall('list_windows', {}, active: true), 'Listing windows…');
    expect(describeToolCall('focus_window', {'title': 'Notepad'}, active: false), 'Focused Notepad');
    expect(describeToolCall('focus_window', {'window_id': 'w1'}, active: true), 'Focusing w1…');
    expect(describeToolCall('focus_window', {}, active: false), 'Focused a window');
    expect(
      describeToolCall('act', {'steps': [{'tool': 'click', 'input': {}}, {'tool': 'type', 'input': {}}]}, active: true),
      'Running 2 desktop actions…',
    );
    expect(describeApprovalAction('open_app', {'name': 'Google Chrome'}, DiveLocale.it), 'Apri Google Chrome');
    expect(describeApprovalAction('focus_window', {'title': 'Notepad'}, DiveLocale.en), 'Focus Notepad');
    expect(describeApprovalAction('act', {'steps': [{}, {}, {}]}, DiveLocale.en), 'Run 3 desktop actions');
    expect(describeApprovalAction('list_windows', null, DiveLocale.en), 'List windows');
    final stroke = {
      'from': {'point': {'x': 1, 'y': 1}},
      'to': {'point': {'x': 9, 'y': 9}},
      'path': [{'x': 5, 'y': 5}],
    };
    expect(describeToolCall('drag', stroke, active: true), 'Drawing a stroke…');
    expect(describeToolCall('drag', stroke, active: false, locale: DiveLocale.it), 'Ho disegnato un tratto');
    expect(describeApprovalAction('drag', stroke, DiveLocale.en), 'Draw a stroke');
    expect(describeApprovalAction('drag', {'path': []}, DiveLocale.en), 'Drag');
    expect(describeApprovalAction('draw', {'strokes': []}, DiveLocale.it), 'Disegna una figura');
    expect(describeToolCall('draw', {'strokes': []}, active: false, locale: DiveLocale.en), 'Drew a figure');
    expect(describeToolCall('done', {'summary': 'ok'}, active: false), 'Finished — ok');
    expect(describeToolCall('custom', null, active: false), 'Ran custom');
    expect(describeToolCall('type', {'text': 'x' * 60}, active: false), 'Typed "${'x' * 47}…"');
  });

  test('builds steps with approvals, frames, durations and run end', () {
    final progress = buildRunProgress([
      _e({'type': 'tool_call', 'toolCallId': 'c1', 'name': 'observe'}, 0),
      _e({'type': 'frame', 'frameId': 'f1', 'path': 'C:/d/f1.jpg', 'width': 10, 'height': 5}, 10),
      _e({'type': 'tool_result', 'toolCallId': 'c1', 'ok': true}, 120),
      _e({'type': 'tool_call', 'toolCallId': 'c2', 'name': 'click', 'input': {'x': 1}}, 200),
      _e({'type': 'approval_request', 'toolCallId': 'c2', 'requestId': 'r1', 'name': 'click'}, 210),
      _e({'type': 'approval_resolved', 'requestId': 'r1', 'allowed': false, 'reason': 'no'}, 1710),
      _e({'type': 'tool_result', 'toolCallId': 'c2', 'ok': false, 'error': 'approval denied'}, 1720),
      _e({'type': 'plan_updated', 'items': ['a', 'b']}),
      _e({'type': 'guard', 'reason': 'repeat'}),
      _e({'type': 'tool_call', 'toolCallId': 'c3', 'name': 'type', 'input': {'text': 'hi'}}, 1800),
      _e({'type': 'run_end', 'finishReason': 'stopped'}, 1900),
    ], prompt: 'do it');

    expect(progress.status, 'stopped');
    expect(progress.plan, ['a', 'b']);
    expect(progress.frames.single.frameId, 'f1');
    expect(progress.notices.single.text, 'repeat');

    final [observe, click, type] = progress.steps;
    expect(observe.status, StepStatus.done);
    expect(observe.title, 'Looked at the screen');
    expect(observe.durationMs, 120);
    expect(observe.frame?.path, 'C:/d/f1.jpg');

    expect(click.status, StepStatus.denied);
    expect(click.approval?.state, 'denied');
    expect(click.waitedMs, 1500);

    expect(type.status, StepStatus.stopped);
    expect(type.displayTitle, 'Typed "hi"');
    expect(type.rawEvents.last.type, 'run_end');
    expect(progress.currentStep, isNull);
  });

  test('running run keeps the active step current', () {
    final progress = buildRunProgress([
      _e({'type': 'tool_call', 'toolCallId': 'c1', 'name': 'scroll', 'input': {'direction': 'Down'}}),
    ]);
    expect(progress.status, 'running');
    expect(progress.currentStep?.displayTitle, 'Scrolling down…');
    expect(buildRunProgress(const []).status, 'idle');
  });

  test('formatStepDuration', () {
    expect(formatStepDuration(null), '—');
    expect(formatStepDuration(250), '250ms');
    expect(formatStepDuration(1500), '1.5s');
  });
}
