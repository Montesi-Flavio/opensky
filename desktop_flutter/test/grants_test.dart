import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/console/approval_history.dart';
import 'package:icode_dive_desktop/src/i18n/i18n.dart';
import 'package:icode_dive_desktop/src/models.dart';
import 'package:icode_dive_desktop/src/popups/pill_app.dart';
import 'package:icode_dive_desktop/src/run_model.dart';
import 'package:icode_dive_desktop/src/shell/popup_channel.dart';
import 'package:icode_dive_desktop/src/shell/protocol.dart';
import 'package:icode_dive_desktop/src/theme.dart';
import 'package:material_ui/material_ui.dart';

class _FakeChannel extends PopupChannel {
  final controller = StreamController<Map<String, dynamic>>.broadcast();
  final requests = <({String type, Map<String, Object?> fields})>[];

  @override
  Stream<Map<String, dynamic>> get messages => controller.stream;

  @override
  void send(String type, [Map<String, Object?> fields = const {}]) {}

  @override
  Future<Object?> request(String type, [Map<String, Object?> fields = const {}]) async {
    requests.add((type: type, fields: fields));
    return null;
  }
}

Future<_FakeChannel> _pumpPill(WidgetTester tester, PillApproval approval) async {
  tester.view.physicalSize = const Size(900, 400);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  final channel = _FakeChannel();
  await tester.pumpWidget(MaterialApp(
    home: Material(type: MaterialType.transparency, child: PillApp(channel: channel)),
  ));
  channel.controller.add({'type': 'show', 'approval': approval.toJson()});
  await tester.pump();
  return channel;
}

void main() {
  test('describeGrant names the action and the application', () {
    expect(describeGrant('click', r'C:\x\HRClient.exe', DiveLocale.it, title: 'DG Presenze'),
        'clic in DG Presenze (HRClient)');
    expect(describeGrant('type', 'notepad.exe', DiveLocale.en), 'typing in notepad');
    expect(appDisplayName('hrclient.exe'), 'hrclient');
  });

  testWidgets('the pill offers Always only for grantable requests and sends it', (tester) async {
    final channel = await _pumpPill(
      tester,
      const PillApproval(requestId: 'apr_1', action: 'Click', countdownMs: 60000),
    );
    expect(find.byKey(const ValueKey('pill-always')), findsNothing);

    channel.controller.add({
      'type': 'show',
      'approval': const PillApproval(requestId: 'apr_2', action: 'Click', countdownMs: 60000, always: 'clicks in HRClient')
          .toJson(),
    });
    await tester.pump();
    expect(find.textContaining('clicks in HRClient'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('pill-always')));
    await tester.pump();
    final confirm = channel.requests.singleWhere((r) => r.type == 'confirm');
    expect(confirm.fields, {'requestId': 'apr_2', 'allow': true, 'always': true});
  });

  testWidgets('grants are listed and revoked', (tester) async {
    var grants = [
      const ApprovalGrant({
        'id': 'g1',
        'tool': 'click',
        'app': 'hrclient.exe',
        'title': 'DG Presenze',
        'createdAt': '2026-12-21T16:00:00Z',
        'uses': 3,
        'lastUsedAt': '2026-12-21T17:00:00Z',
      }),
      const ApprovalGrant({'id': 'g2', 'tool': 'type', 'app': 'notepad.exe', 'createdAt': '2026-12-21T15:00:00Z'}),
    ];
    final revoked = <String?>[];
    await tester.pumpWidget(MaterialApp(
      theme: buildDiveTheme(),
      home: Scaffold(
        body: DiveI18n(
          translator: Translator.english,
          child: GrantList(
            listGrants: () async => grants,
            revokeGrants: ({String? id}) async {
              revoked.add(id);
              grants = [for (final g in grants) if (id != null && g.id != id) g];
            },
            available: true,
          ),
        ),
      ),
    ));
    await tester.pumpAndSettle();
    expect(find.text('Clicks in DG Presenze (hrclient)'), findsOneWidget);
    expect(find.textContaining('used 3 times'), findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('revoke-g1')));
    await tester.pumpAndSettle();
    expect(revoked, ['g1']);
    expect(find.byKey(const ValueKey('grant-g1')), findsNothing);
    expect(find.byKey(const ValueKey('grant-g2')), findsOneWidget);
    // Revoke all is offered only for several grants.
    expect(find.byKey(const ValueKey('revoke-all-grants')), findsNothing);
  });

  test('an action allowed by a grant shows in the history', () {
    final run = RunDetail(
      meta: const RunMeta({'runId': 'r1', 'text': 'pausa', 'finishedAt': '2026-12-21T16:10:00Z'}),
      events: [
        const RunEvent({'type': 'tool_call', 'toolCallId': 'c1', 'name': 'click', 'input': {}}),
        const RunEvent({
          'type': 'approval_resolved',
          'toolCallId': 'c1',
          'name': 'click',
          'allowed': true,
          'reason': 'always allowed',
          'grantId': 'g1',
          'timestamp': '2026-12-21T16:05:00Z',
        }),
        const RunEvent({'type': 'tool_result', 'toolCallId': 'c1', 'name': 'click', 'ok': true}),
        const RunEvent({'type': 'tool_call', 'toolCallId': 'c2', 'name': 'click', 'input': {}}),
        const RunEvent({
          'type': 'approval_resolved',
          'toolCallId': 'c2',
          'name': 'click',
          'allowed': true,
          'reason': 'always allowed',
          'timestamp': '2026-12-21T16:06:00Z',
        }),
      ],
    );
    final records = approvalsOf(run);
    expect(records.map((r) => r.state), ['allowed', 'allowed']);
    expect(records.map((r) => r.requestId).toSet().length, 2, reason: 'grant uses need distinct keys');
    expect(records.first.reason, 'always allowed');
    expect(records.first.requestedAt, DateTime.utc(2026, 12, 21, 16, 6));
  });
}
