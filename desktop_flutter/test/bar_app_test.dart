import 'dart:async';

import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/popups/bar_app.dart';
import 'package:icode_dive_desktop/src/shell/popup_channel.dart';
import 'package:icode_dive_desktop/src/shell/protocol.dart';
import 'package:material_ui/material_ui.dart';

class _FakeChannel extends PopupChannel {
  final controller = StreamController<Map<String, dynamic>>.broadcast();
  final sent = <({String type, Map<String, Object?> fields})>[];
  final requests = <String>[];
  final requestFields = <Map<String, Object?>>[];

  /// What the main engine answers.
  Object? reply;
  int drags = 0;

  @override
  Stream<Map<String, dynamic>> get messages => controller.stream;

  @override
  void send(String type, [Map<String, Object?> fields = const {}]) => sent.add((type: type, fields: fields));

  @override
  Future<Object?> request(String type, [Map<String, Object?> fields = const {}]) async {
    requests.add(type);
    requestFields.add(fields);
    return reply;
  }

  @override
  void startDrag() => drags++;

  void state({
    bool alive = true,
    String live = 'idle',
    BarAnchor anchor = BarAnchor.bottomRight,
    String? message,
    bool agent = false,
    bool recording = false,
    double? maxHeight,
  }) =>
      controller.add({
        'type': 'state',
        'state': BarState(
          sidecarAlive: alive,
          liveState: live,
          anchor: anchor,
          sidecarMessage: message,
          agentMode: agent,
          recording: recording,
          maxHeight: maxHeight,
        ).toJson(),
      });

  void live(Map<String, Object?> event) => controller.add({'type': 'live', 'event': event});
}

Future<_FakeChannel> _pumpBar(WidgetTester tester) async {
  final channel = _FakeChannel();
  await tester.pumpWidget(MaterialApp(
    home: Material(
      type: MaterialType.transparency,
      child: SizedBox(width: 400, height: 300, child: BarApp(channel: channel)),
    ),
  ));
  channel.state();
  await tester.pump(const Duration(milliseconds: 50));
  return channel;
}

Future<void> _settle(WidgetTester tester) => tester.pump(const Duration(milliseconds: 300));

BarAppState _bar(WidgetTester tester) => tester.state<BarAppState>(find.byType(BarApp));

void main() {
  testWidgets('reports ready, its size and the clickable orb', (tester) async {
    final channel = await _pumpBar(tester);
    await _settle(tester);
    expect(channel.sent.first.type, 'ready');
    final resize = channel.sent.lastWhere((m) => m.type == 'resize').fields;
    expect(resize['width'], greaterThanOrEqualTo(68 + 64));
    expect(resize['height'], greaterThanOrEqualTo(68 + 54));
    final regions = channel.sent.lastWhere((m) => m.type == 'setClickThrough').fields;
    expect(regions['enabled'], isTrue);
    expect((regions['regions']! as List).single, containsPair('width', 68));
  });

  testWidgets('the orb starts, stops and interrupts the session', (tester) async {
    final channel = await _pumpBar(tester);
    await tester.tap(find.byKey(const ValueKey('orb')));
    await _settle(tester);
    expect(channel.requests, ['liveMic']);

    channel.state(live: 'listening');
    await _settle(tester);
    expect(find.text('Listening'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('orb')));
    await _settle(tester);
    expect(channel.requests.last, 'liveStop');

    channel.state(live: 'speaking');
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('orb')));
    await _settle(tester);
    expect(channel.requests.last, 'liveInterrupt');
  });

  testWidgets('the global shortcut toggles listening', (tester) async {
    final channel = await _pumpBar(tester);
    channel.controller.add({'type': 'toggleListening'});
    await _settle(tester);
    expect(channel.requests, ['liveMic']);
    channel.state(live: 'listening');
    await _settle(tester);
    // Toggles closer than 250 ms (wall clock) are ignored.
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 260)));
    channel.controller.add({'type': 'toggleListening'});
    await _settle(tester);
    expect(channel.requests.last, 'liveStop');
  });

  testWidgets('an approval shows the caption and badge and ignores orb clicks', (tester) async {
    final channel = await _pumpBar(tester);
    channel.state(live: 'acting');
    channel.live({'type': 'approval_request', 'requestId': 'r1', 'callId': 'c1', 'name': 'click'});
    await _settle(tester);
    expect(_bar(tester).visualState, OrbVisualState.approval);
    expect(find.text('Needs approval'), findsOneWidget);
    expect(find.text('Say “approve” or “deny”'), findsOneWidget);
    expect(find.byKey(const ValueKey('orb-badge')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('orb')));
    await _settle(tester);
    expect(channel.requests, isEmpty);

    channel.live({'type': 'tool_result', 'callId': 'c1', 'name': 'click', 'ok': false, 'status': 'cancelled', 'error': 'cancelled: user took over input'});
    await _settle(tester);
    expect(_bar(tester).liveApproval, isNull);
    expect(_bar(tester).liveToolStatus, 'You took over');
  });

  testWidgets('an answered approval of an act step stops waiting', (tester) async {
    final channel = await _pumpBar(tester);
    channel.state(live: 'acting');
    // The step's callId is not the one of the act call's tool_result.
    channel.live({'type': 'approval_request', 'requestId': 'r1', 'callId': 'c1-3', 'name': 'press'});
    await _settle(tester);
    expect(_bar(tester).visualState, OrbVisualState.approval);

    channel.live({'type': 'approval_resolved', 'requestId': 'r0', 'callId': 'c0', 'allowed': true});
    channel.live({'type': 'approval_resolved', 'callId': 'c0', 'allowed': true, 'reason': 'always allowed'});
    await _settle(tester);
    expect(_bar(tester).liveApproval, isNotNull);

    channel.live({'type': 'approval_resolved', 'requestId': 'r1', 'callId': 'c1-3', 'name': 'press', 'allowed': true});
    await _settle(tester);
    expect(_bar(tester).liveApproval, isNull);
    expect(_bar(tester).visualState, isNot(OrbVisualState.approval));

    channel.live({'type': 'approval_request', 'requestId': 'r2', 'callId': 'c1-4', 'name': 'press'});
    channel.live({'type': 'approval_resolved', 'requestId': 'r2', 'callId': 'c1-4', 'name': 'press', 'allowed': false});
    await _settle(tester);
    expect(_bar(tester).liveApproval, isNull);
    expect(_bar(tester).liveToolStatus, isNull);
  });

  testWidgets('right-click opens the menu; Quit and Settings go to the main engine', (tester) async {
    final channel = await _pumpBar(tester);
    final orb = find.byKey(const ValueKey('orb'));
    await tester.tap(orb, buttons: kSecondaryButton);
    await _settle(tester);
    expect(find.text('Start listening'), findsOneWidget);
    expect(find.text('Ctrl+Shift+Space'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('orb-menu-settings')));
    await _settle(tester);
    expect(channel.sent.where((m) => m.type == 'openConsole').single.fields['section'], 'settings');
    expect(_bar(tester).menuOpen, isFalse);

    await tester.tap(orb, buttons: kSecondaryButton);
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('orb-menu-quit')));
    await _settle(tester);
    expect(channel.sent.map((m) => m.type), contains('quit'));
  });

  testWidgets('New conversation starts one from the menu (fork addition)', (tester) async {
    final channel = await _pumpBar(tester);
    await tester.tap(find.byKey(const ValueKey('orb')), buttons: kSecondaryButton);
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('orb-menu-new')));
    await _settle(tester);
    expect(channel.requests, ['liveNew']);
    expect(_bar(tester).menuOpen, isFalse);
  });

  testWidgets('typed turns go through the menu (fork addition)', (tester) async {
    final channel = await _pumpBar(tester);
    await tester.tap(find.byKey(const ValueKey('orb')), buttons: kSecondaryButton);
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('orb-menu-type')));
    await _settle(tester);
    await tester.enterText(find.byKey(const ValueKey('bar-input')), 'open the report');
    await tester.testTextInput.receiveAction(TextInputAction.done);
    await _settle(tester);
    expect(channel.requests, ['liveText']);
    expect(_bar(tester).typing, isFalse);
  });

  testWidgets('a window resize reports the clickable regions again', (tester) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(292, 329);
    addTearDown(tester.view.reset);
    final channel = _FakeChannel();
    await tester.pumpWidget(MaterialApp(
      home: Material(type: MaterialType.transparency, child: BarApp(channel: channel)),
    ));
    channel.state();
    await tester.pump(const Duration(milliseconds: 50));
    _bar(tester).toggleMenu();
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('orb-menu-type')));
    await _settle(tester);
    expect(_bar(tester).typing, isTrue);
    List<Object?> lastRegions() =>
        channel.sent.lastWhere((m) => m.type == 'setClickThrough').fields['regions']! as List<Object?>;
    final before = lastRegions();

    // The main engine sizes the window to the stage; the text field moves.
    final stage = channel.sent.lastWhere((m) => m.type == 'resize').fields;
    tester.view.physicalSize = Size((stage['width']! as int).toDouble(), (stage['height']! as int).toDouble());
    await tester.pump();
    await tester.pump();
    final after = lastRegions();
    expect(after, isNot(equals(before)));
    final field = tester.getRect(find.byKey(const ValueKey('bar-input')));
    final slot = after.cast<Map<String, int>>().firstWhere((r) => r['width']! > 68);
    expect(Rect.fromLTWH(slot['x']!.toDouble(), slot['y']!.toDouble(), slot['width']!.toDouble(), slot['height']!.toDouble())
        .contains(field.center), isTrue);
  });

  testWidgets('dragging the orb starts the native move loop', (tester) async {
    final channel = await _pumpBar(tester);
    await tester.drag(find.byKey(const ValueKey('orb')), const Offset(40, -30));
    await _settle(tester);
    expect(channel.drags, 1);
    expect(channel.sent.map((m) => m.type), contains('dragStart'));
    expect(channel.requests, isEmpty);
  });

  testWidgets('offline and error captions', (tester) async {
    final channel = await _pumpBar(tester);
    channel.state(alive: false, message: 'sidecar exited');
    await _settle(tester);
    expect(_bar(tester).visualState, OrbVisualState.offline);
    expect(find.text('Runtime offline'), findsOneWidget);
    expect(find.text('Right-click → Open Console for details'), findsOneWidget);

    channel.state();
    channel.controller.add({'type': 'error', 'message': 'boom'});
    await _settle(tester);
    expect(_bar(tester).visualState, OrbVisualState.error);
    expect(find.text('boom'), findsOneWidget);
  });

  testWidgets('a top anchor puts the caption below the orb', (tester) async {
    final channel = await _pumpBar(tester);
    channel.state(live: 'listening', anchor: BarAnchor.topLeft);
    await _settle(tester);
    final caption = tester.getCenter(find.byKey(const ValueKey('orb-caption')));
    final orb = tester.getCenter(find.byKey(const ValueKey('orb')));
    expect(caption.dy, greaterThan(orb.dy));
  });

  testWidgets('agent mode: the orb records, sends and interrupts', (tester) async {
    final channel = await _pumpBar(tester);
    Future<String> click({required String live, bool recording = false}) async {
      channel.state(live: live, agent: true, recording: recording);
      await _settle(tester);
      await tester.tap(find.byKey(const ValueKey('orb')));
      await _settle(tester);
      return channel.requests.last;
    }

    expect(await click(live: 'idle'), 'liveMic');
    expect(await click(live: 'listening', recording: true), 'agentCommit');
    expect(await click(live: 'transcribing'), 'liveInterrupt');
    expect(find.text('Transcribing…'), findsOneWidget);
    expect(await click(live: 'thinking'), 'liveInterrupt');
    expect(await click(live: 'ready'), 'agentRecord');
    expect(find.text('Tap to talk'), findsOneWidget);
    expect(_bar(tester).visualState, OrbVisualState.idle);
  });

  testWidgets('agent mode: the shortcut records and sends, the menu stops', (tester) async {
    final channel = await _pumpBar(tester);
    Future<String> toggle({required String live, bool recording = false}) async {
      channel.state(live: live, agent: true, recording: recording);
      await _settle(tester);
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 260)));
      channel.controller.add({'type': 'toggleListening'});
      await _settle(tester);
      return channel.requests.last;
    }

    expect(await toggle(live: 'ready'), 'agentRecord');
    expect(await toggle(live: 'listening', recording: true), 'agentCommit');
    expect(await toggle(live: 'acting'), 'liveInterrupt');
    _bar(tester).toggleMenu();
    await _settle(tester);
    await tester.tap(find.byKey(const ValueKey('orb-menu-toggle')));
    await _settle(tester);
    expect(channel.requests.last, 'liveStop');
  });

  testWidgets('agent mode: an approval is answered by recording', (tester) async {
    final channel = await _pumpBar(tester);
    channel.state(live: 'acting', agent: true);
    channel.live({'type': 'approval_request', 'requestId': 'r1', 'callId': 'c1', 'name': 'click'});
    await _settle(tester);
    expect(find.text('Tap the orb, then say “approve” or “deny”'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('orb')));
    await _settle(tester);
    expect(channel.requests, ['agentRecord']);

    channel.state(live: 'listening', agent: true, recording: true);
    await _settle(tester);
    expect(_bar(tester).visualState, OrbVisualState.listening);
    expect(find.text('Say “approve” or “deny”'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('orb')));
    await _settle(tester);
    expect(channel.requests, ['agentRecord', 'agentCommit']);
  });

  testWidgets('the reply stays after the turn, until the next one', (tester) async {
    final channel = await _pumpBar(tester);
    channel.state(live: 'speaking', agent: true);
    channel.live({'type': 'output_text', 'text': 'Done.', 'final': true});
    channel.live({'type': 'turn_end'});
    channel.state(live: 'ready', agent: true);
    await _settle(tester);
    expect(find.text('Ready'), findsOneWidget);
    expect(find.text('Done.'), findsOneWidget);
    // A typed turn goes straight to thinking.
    channel.state(live: 'thinking', agent: true);
    channel.live({'type': 'output_text', 'delta': 'Next'});
    await _settle(tester);
    expect(_bar(tester).liveReply, 'Next');
  });

  group('coding handoff', () {
    const choice = {
      'type': 'harness_choice',
      'harnessChoice': {
        'status': 'pending',
        'pendingId': 'p1',
        'originalText': 'fix the login',
        'finalPrompt': 'Fix the login form',
        'visualContext': {
          'windowTitle': 'Login',
          'processName': 'chrome.exe',
          'elements': [
            {'id': 'e1', 'role': 'button', 'name': 'Sign in'},
          ],
        },
        'defaultWorkspaceId': 'w1',
        'defaultHarness': 'claude',
        'workspaces': [
          {'id': 'w1', 'name': 'web'},
          {'id': 'w2', 'name': 'api'},
        ],
        'harnesses': [
          {'id': 'claude', 'label': 'Claude Code', 'available': true},
          {'id': 'codex', 'label': 'Codex', 'available': false},
        ],
      },
    };

    Future<_FakeChannel> pumpCard(WidgetTester tester, {double maxHeight = 820}) async {
      tester.view.devicePixelRatio = 1;
      tester.view.physicalSize = const Size(560, 820);
      addTearDown(tester.view.reset);
      final channel = _FakeChannel();
      await tester.pumpWidget(MaterialApp(
        home: Material(type: MaterialType.transparency, child: BarApp(channel: channel)),
      ));
      channel.state(live: 'acting', agent: true, maxHeight: maxHeight);
      channel.live(choice);
      await tester.pump(const Duration(milliseconds: 50));
      await _settle(tester);
      return channel;
    }

    testWidgets('shows what would be sent and sends the edited prompt', (tester) async {
      final channel = await pumpCard(tester);
      expect(_bar(tester).visualState, OrbVisualState.approval);
      expect(find.text('“fix the login”'), findsOneWidget);
      expect(find.text('→ Claude Code · web'), findsOneWidget);
      expect(find.textContaining('Login · chrome.exe'), findsOneWidget);
      expect(find.textContaining('Sign in'), findsOneWidget);
      expect(find.text('Codex'), findsNothing, reason: 'not installed');
      final regions = channel.sent.lastWhere((m) => m.type == 'setClickThrough').fields['regions']! as List;
      expect(regions, hasLength(2), reason: 'the card takes clicks');

      await tester.tap(find.byKey(const ValueKey('handoff-workspace-w2')));
      await tester.enterText(find.byKey(const ValueKey('handoff-prompt')), 'Fix it well');
      await _settle(tester);
      channel.reply = 'dispatched';
      await tester.tap(find.byKey(const ValueKey('handoff-confirm')));
      await _settle(tester);
      expect(channel.requests, ['harnessResolve']);
      expect(channel.requestFields.single, {
        'pendingId': 'p1',
        'action': 'select',
        'workspaceId': 'w2',
        'harness': 'claude',
        'prompt': 'Fix it well',
      });
      expect(_bar(tester).handoff, isNull);
    });

    testWidgets('an empty prompt cannot be sent; Esc cancels', (tester) async {
      final channel = await pumpCard(tester);
      await tester.enterText(find.byKey(const ValueKey('handoff-prompt')), '  ');
      await _settle(tester);
      await tester.tap(find.byKey(const ValueKey('handoff-confirm')));
      await _settle(tester);
      expect(channel.requests, isEmpty);
      channel.reply = 'cancelled';
      await tester.sendKeyEvent(LogicalKeyboardKey.escape);
      await _settle(tester);
      expect(channel.requestFields.single, {'pendingId': 'p1', 'action': 'cancel'});
      expect(_bar(tester).handoff, isNull);
    });

    testWidgets('a cancelled folder picker keeps the card; an answer by voice closes it', (tester) async {
      final channel = await pumpCard(tester);
      await tester.tap(find.byKey(const ValueKey('handoff-folder')));
      await _settle(tester);
      expect(channel.requests, ['harnessChooseFolder']);
      expect(_bar(tester).handoff, isNotNull);

      channel.live({
        'type': 'harness_choice',
        'harnessChoice': {'status': 'resolved', 'pendingId': 'p1'},
      });
      channel.live({
        'type': 'harness_status',
        'harnessStatus': {'workspaceName': 'web', 'harnessLabel': 'Claude Code'},
      });
      await _settle(tester);
      expect(_bar(tester).handoff, isNull);
      expect(find.text('web · Claude Code'), findsOneWidget);
    });

    testWidgets('fits a short screen and keeps its buttons in view', (tester) async {
      await pumpCard(tester, maxHeight: 520);
      final card = tester.getSize(find.byKey(const ValueKey('handoff-card')));
      expect(card.height, lessThanOrEqualTo(520 - 134));
      expect(find.byKey(const ValueKey('handoff-confirm')).hitTestable(), findsOneWidget);
    });
  });
}
