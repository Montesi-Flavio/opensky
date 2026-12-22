import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/console/approval_history.dart';
import 'package:icode_dive_desktop/src/i18n/i18n.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/theme.dart';
import 'package:material_ui/material_ui.dart';

RunDetail _run(String id, List<Map<String, dynamic>> events, {bool finished = true}) => RunDetail(
  meta: RunMeta({
    'runId': id,
    'text': 'apri DG Presenze',
    'startedAt': '2026-12-21T15:48:00Z',
    if (finished) 'finishedAt': '2026-12-21T15:50:00Z',
  }),
  events: [for (final e in events) RunEvent(e)],
);

Map<String, dynamic> _call(String id, String name, Map<String, dynamic> input) => {
  'type': 'tool_call',
  'toolCallId': id,
  'name': name,
  'input': input,
  'timestamp': '2026-12-21T15:48:37Z',
};

Map<String, dynamic> _request(String id, String requestId, String name, {String at = '2026-12-21T15:48:38Z'}) => {
  'type': 'approval_request',
  'toolCallId': id,
  'requestId': requestId,
  'name': name,
  'reason': 'side-effect action requires approval',
  'timestamp': at,
};

void main() {
  test('reads the decision of new journals', () {
    final records = approvalsOf(
      _run('r1', [
        _call('c1', 'press', {'keys': 'Enter'}),
        _request('c1', 'apr_1', 'press'),
        {
          'type': 'approval_resolved',
          'toolCallId': 'c1',
          'requestId': 'apr_1',
          'allowed': false,
          'reason': 'not now',
          'timestamp': '2026-12-21T15:48:41Z',
        },
        {'type': 'tool_result', 'toolCallId': 'c1', 'name': 'press', 'ok': false, 'error': 'approval denied: not now'},
        _call('c2', 'type', {'text': 'ciao'}),
        _request('c2', 'apr_2', 'type', at: '2026-12-21T15:49:00Z'),
        {
          'type': 'approval_resolved',
          'toolCallId': 'c2',
          'requestId': 'apr_2',
          'allowed': true,
          'timestamp': '2026-12-21T15:49:02Z',
        },
        {'type': 'tool_result', 'toolCallId': 'c2', 'name': 'type', 'ok': true},
      ]),
    );
    expect(records.map((r) => r.state), ['allowed', 'denied']);
    expect(records.last.reason, 'not now');
    expect(records.last.waitedMs, 3000);
    expect(records.first.reason, 'side-effect action requires approval');
    expect(records.first.requestedAt, DateTime.utc(2026, 12, 21, 15, 49));
  });

  test('infers the decision of journals without approval_resolved', () {
    final records = approvalsOf(
      _run('r2', [
        _call('c1', 'press', {'keys': 'Enter'}),
        _request('c1', 'apr_1', 'press'),
        {'type': 'tool_result', 'toolCallId': 'c1', 'name': 'press', 'ok': true},
        _call('c2', 'click', {}),
        _request('c2', 'apr_2', 'click'),
        {'type': 'tool_result', 'toolCallId': 'c2', 'name': 'click', 'ok': false, 'error': 'approval timed out'},
        _call('c3', 'click', {}),
        _request('c3', 'apr_3', 'click'),
      ]),
    );
    expect(records.map((r) => r.state), ['unanswered', 'denied', 'allowed']);
  });

  test('an approval of a running session stays pending', () {
    final records = approvalsOf(
      _run('r3', [
        _call('c1', 'press', {'keys': 'Enter'}),
        _request('c1', 'apr_1', 'press'),
      ], finished: false),
    );
    expect(records.single.state, 'pending');
  });

  testWidgets('lists, filters and opens approvals', (tester) async {
    final opened = <String>[];
    final runs = {
      'r1': _run('r1', [
        _call('c1', 'press', {'keys': 'Enter'}),
        _request('c1', 'apr_1', 'press'),
        {'type': 'approval_resolved', 'toolCallId': 'c1', 'requestId': 'apr_1', 'allowed': true},
      ]),
      'r2': _run('r2', [
        _call('c1', 'click', {}),
        _request('c1', 'apr_1', 'click'),
        {'type': 'approval_resolved', 'toolCallId': 'c1', 'requestId': 'apr_1', 'allowed': false},
      ]),
    };
    await tester.pumpWidget(
      MaterialApp(
        theme: buildDiveTheme(),
        home: Scaffold(
          // The app's translator scope: the history must not read it in
          // initState.
          body: DiveI18n(
            translator: Translator.english,
            child: ApprovalHistory(
              listRuns: () async => [for (final r in runs.values) r.meta],
              getRun: (id) async => runs[id]!,
              available: true,
              onOpenRun: opened.add,
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('approval-r1-apr_1')), findsOneWidget);
    expect(find.byKey(const ValueKey('approval-r2-apr_1')), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('approval-filter-denied')));
    await tester.pump();
    expect(find.byKey(const ValueKey('approval-r1-apr_1')), findsNothing);
    expect(find.byKey(const ValueKey('approval-r2-apr_1')), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('approval-r2-apr_1')));
    expect(opened, ['r2']);
  });

  testWidgets('says when nothing was asked', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        theme: buildDiveTheme(),
        home: Scaffold(
          body: ApprovalHistory(
            listRuns: () async => const [],
            getRun: (id) async => throw StateError('unused'),
            available: true,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('No approval was requested in the recent sessions.'), findsOneWidget);
  });
}
