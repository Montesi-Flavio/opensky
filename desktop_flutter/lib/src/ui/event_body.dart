import 'dart:convert';

import 'package:material_ui/material_ui.dart';

import '../models.dart';
import '../theme.dart';

String compactJson(Object? value) {
  if (value == null) {
    return '';
  }
  try {
    return jsonEncode(value);
  } on Object {
    return '$value';
  }
}

Color eventTypeColor(String type) => switch (type) {
      'frame' => DiveColors.accent,
      'approval_request' => DiveColors.amber,
      'guard' || 'run_end' => DiveColors.red,
      _ => DiveColors.eventType,
    };

/// One-line summary of a run event. Port of EventBody in App.tsx.
class EventBody extends StatelessWidget {
  const EventBody(this.event, {super.key});

  final RunEvent event;

  static const _text = TextStyle(color: DiveColors.body, fontSize: 12);
  static final _mono = mono();
  static final _tool = mono(size: 12, color: DiveColors.accent, weight: FontWeight.w600);
  static const _ok = TextStyle(color: DiveColors.green, fontWeight: FontWeight.w600);
  static const _fail = TextStyle(color: DiveColors.red, fontWeight: FontWeight.w600);

  @override
  Widget build(BuildContext context) {
    return Text.rich(TextSpan(style: _text, children: _spans()));
  }

  List<InlineSpan> _spans() {
    final e = event;
    String suffix(String? value) => value != null && value.isNotEmpty ? ' · $value' : '';
    switch (e.type) {
      case 'state':
        return [TextSpan(text: 'state → ${e.stateName ?? ''}')];
      case 'tool_call':
        return [
          TextSpan(text: e.name ?? '', style: _tool),
          const TextSpan(text: '  '),
          TextSpan(text: compactJson(e.input), style: _mono),
        ];
      case 'tool_result':
        final ok = e.ok == true;
        return [
          TextSpan(text: ok ? 'ok' : 'failed', style: ok ? _ok : _fail),
          const TextSpan(text: '  '),
          TextSpan(text: _firstNonEmpty(e.text, e.error)),
        ];
      case 'frame':
        final size = e.width != null && e.height != null && e.width != 0 && e.height != 0
            ? ' · ${e.width}×${e.height}'
            : '';
        return [
          const TextSpan(text: 'frame '),
          TextSpan(text: e.frameId ?? '', style: _mono),
          TextSpan(text: size),
        ];
      case 'approval_request':
        return [
          const TextSpan(text: 'approval requested · '),
          TextSpan(text: e.name ?? '', style: _tool),
          TextSpan(text: suffix(e.reason)),
        ];
      case 'approval_resolved':
        return [
          TextSpan(text: 'approval ${e.allowed == true ? 'allowed' : 'denied'}${suffix(e.reason)}'),
        ];
      case 'plan_updated':
        return [TextSpan(text: 'plan updated · ${e.items?.length ?? 0} items')];
      case 'mark':
        return [TextSpan(text: 'mark (${e.x ?? ''}, ${e.y ?? ''})${suffix(e.label)}')];
      case 'guard':
        return [TextSpan(text: 'guard · ${e.reason ?? ''}${suffix(e.text)}')];
      case 'context_compacted':
        return [
          TextSpan(
            text: 'context compacted · dropped ${e.droppedMessages ?? 0}'
                ' · ~${e.estimatedTokens ?? 0} tokens',
          ),
        ];
      case 'run_end':
        return [
          const TextSpan(text: 'finished · '),
          TextSpan(text: e.finishReason ?? '', style: _mono),
          TextSpan(text: '${suffix(e.summary)}${suffix(e.error)}'),
        ];
      default:
        return [TextSpan(text: compactJson(e.data))];
    }
  }

  static String _firstNonEmpty(String? a, String? b) {
    if (a != null && a.isNotEmpty) {
      return a;
    }
    return b ?? '';
  }
}
