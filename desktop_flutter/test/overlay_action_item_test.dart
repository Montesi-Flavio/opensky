import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/popups/overlay_action_item.dart';
import 'package:icode_dive_desktop/src/popups/overlay_app.dart';
import 'package:icode_dive_desktop/src/shell/popup_channel.dart';
import 'package:icode_dive_desktop/src/shell/protocol.dart';
import 'package:material_ui/material_ui.dart';

class _FakeChannel extends PopupChannel {
  final controller = StreamController<Map<String, dynamic>>.broadcast();
  final sent = <String>[];

  @override
  Stream<Map<String, dynamic>> get messages => controller.stream;

  @override
  void send(String type, [Map<String, Object?> fields = const {}]) => sent.add(type);
}

Widget _host(Widget child) => Directionality(
      textDirection: TextDirection.ltr,
      child: MediaQuery(
        data: const MediaQueryData(size: Size(800, 600)),
        child: SizedBox(width: 800, height: 600, child: child),
      ),
    );

OverlayAction _action(OverlayActionKind kind) => OverlayAction(
      id: 'a-${kind.name}',
      kind: kind,
      label: 'Label ${kind.name}',
      x: 300,
      y: 200,
      fromX: 100,
      fromY: 100,
      toX: 400,
      toY: 300,
      cursorX: 50,
      cursorY: 60,
      bounds: const OverlayRect(250, 180, 100, 40),
      button: kind == OverlayActionKind.click ? 'right' : null,
      count: 1,
      direction: 'up',
      amount: 3,
      keys: const ['ctrl', 'c'],
      text: 'hello world, this is a fairly long string typed by the model',
      durationMs: 300,
      glideMs: 200,
    );

void main() {
  test('formatKeycap names keys like the keyboard HUD', () {
    expect(formatKeycap('ctrl'), 'Ctrl');
    expect(formatKeycap(' C '), 'C');
    expect(formatKeycap('escape'), 'Esc');
    expect(formatKeycap('down'), '↓');
    expect(formatKeycap('enter'), 'Enter');
    expect(formatKeycap(''), '');
    expect(formatKeycap('pagedown'), 'Pagedown');
  });

  for (final motion in OverlayMotion.values) {
    for (final kind in OverlayActionKind.values) {
      testWidgets('${kind.name} renders in ${motion.name} motion', (tester) async {
        await tester.pumpWidget(_host(OverlayActionItem(
          action: _action(kind),
          viewport: const Size(800, 600),
          motion: motion,
        )));
        for (var i = 0; i < 20; i++) {
          await tester.pump(const Duration(milliseconds: 50));
        }
        expect(tester.takeException(), isNull);
        await tester.pumpWidget(const SizedBox());
      });
    }
  }

  testWidgets('a result replaces the label after the action had time to read', (tester) async {
    final action = _action(OverlayActionKind.click);
    await tester.pumpWidget(_host(OverlayActionItem(action: action, viewport: const Size(800, 600))));
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.text('Label click'), findsOneWidget);
    await tester.pumpWidget(_host(OverlayActionItem(
      action: action,
      viewport: const Size(800, 600),
      result: OverlayActionResult(id: action.id, outcome: OverlayActionOutcome.success, label: 'Done'),
    )));
    await tester.pump(const Duration(milliseconds: 100));
    expect(find.text('Done'), findsNothing);
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 50));
    }
    expect(find.text('Done'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('a takeover result shows at once', (tester) async {
    final action = _action(OverlayActionKind.drag);
    await tester.pumpWidget(_host(OverlayActionItem(
      action: action,
      viewport: const Size(800, 600),
      result: OverlayActionResult(id: action.id, outcome: OverlayActionOutcome.takeover, label: 'You took over'),
    )));
    await tester.pump(const Duration(milliseconds: 16));
    expect(find.text('You took over'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('OverlayApp shows actions unless feedback is off', (tester) async {
    final channel = _FakeChannel();
    await tester.pumpWidget(_host(OverlayApp(channel: channel)));
    expect(channel.sent, contains('ready'));

    channel.controller.add({'type': 'action', 'action': _action(OverlayActionKind.press).toJson()});
    await tester.pump(const Duration(milliseconds: 16));
    expect(find.byType(OverlayActionItem), findsOneWidget);
    expect(find.text('Ctrl'), findsOneWidget);

    channel.controller.add({'type': 'actionFeedback', 'mode': 'off'});
    await tester.pump(const Duration(milliseconds: 16));
    expect(find.byType(OverlayActionItem), findsNothing);

    channel.controller.add({'type': 'actionFeedback', 'mode': 'subtle'});
    await tester.pump(const Duration(milliseconds: 16));
    expect(find.byType(OverlayActionItem), findsOneWidget);

    channel.controller.add({
      'type': 'actionClear',
      'ids': ['a-press'],
    });
    await tester.pump(const Duration(milliseconds: 16));
    expect(find.byType(OverlayActionItem), findsNothing);
    await tester.pumpWidget(const SizedBox());
    await channel.controller.close();
  });
}
