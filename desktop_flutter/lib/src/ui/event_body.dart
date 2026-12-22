import 'dart:convert';

import 'package:material_ui/material_ui.dart';

import '../i18n/errors.dart';
import '../i18n/i18n.dart';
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

/// One-line summary of a run event. Port of desktop/src/renderer/EventBody.tsx.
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
    return Text.rich(TextSpan(style: _text, children: _spans(context.t)));
  }

  /// The catalog text of [key] with [placeholder] replaced by [value], so the
  /// value can keep its own style.
  static List<InlineSpan> _template(Translator t, String key, String placeholder, InlineSpan value) {
    final template = t(key);
    final marker = '{$placeholder}';
    final index = template.indexOf(marker);
    if (index < 0) return [TextSpan(text: template), value];
    final after = template.substring(index + marker.length);
    return [
      if (index > 0) TextSpan(text: template.substring(0, index)),
      value,
      if (after.isNotEmpty) TextSpan(text: after),
    ];
  }

  List<InlineSpan> _spans(Translator t) {
    final e = event;
    String suffix(String? value) => value != null && value.isNotEmpty ? ' · $value' : '';
    String localized(String? value) =>
        value != null && value.isNotEmpty ? localizeSidecarMessage(value, t.locale) : '';
    switch (e.type) {
      case 'state':
        return [TextSpan(text: t('event.state', {'state': e.stateName ?? ''}))];
      case 'user_text' || 'assistant_text':
        return [
          TextSpan(text: t(e.type == 'user_text' ? 'event.userText' : 'event.assistantText'), style: _tool),
          TextSpan(text: '  ${e.text ?? ''}'),
        ];
      case 'tool_call':
        return [
          TextSpan(text: e.name ?? '', style: _tool),
          const TextSpan(text: '  '),
          TextSpan(text: compactJson(e.input), style: _mono),
        ];
      case 'tool_result':
        final ok = e.ok == true;
        return [
          TextSpan(text: ok ? t('event.resultOk') : t('event.resultFailed'), style: ok ? _ok : _fail),
          const TextSpan(text: '  '),
          TextSpan(text: (e.text ?? '').isNotEmpty ? e.text : localized(e.error)),
        ];
      case 'frame':
        final size = e.width != null && e.height != null && e.width != 0 && e.height != 0
            ? ' · ${e.width}×${e.height}'
            : '';
        return [
          ..._template(t, 'event.frame', 'frameId', TextSpan(text: e.frameId ?? '', style: _mono)),
          TextSpan(text: size),
        ];
      case 'approval_request':
        return [
          ..._template(t, 'event.approvalRequested', 'name', TextSpan(text: e.name ?? '', style: _tool)),
          TextSpan(text: suffix(localized(e.reason))),
        ];
      case 'approval_resolved':
        final resolved = e.allowed == true ? t('event.approvalAllowed') : t('event.approvalDenied');
        return [TextSpan(text: '$resolved${suffix(localized(e.reason))}')];
      case 'plan_updated':
        return [TextSpan(text: t('event.planUpdated', {'count': e.items?.length ?? 0}))];
      case 'mark':
        return [TextSpan(text: '${t('event.mark', {'x': e.x ?? 0, 'y': e.y ?? 0})}${suffix(e.label)}')];
      case 'guard':
        return [TextSpan(text: '${t('event.guard', {'reason': e.reason ?? ''})}${suffix(e.text)}')];
      case 'context_compacted':
        return [
          TextSpan(
            text: t('event.contextCompacted', {
              'dropped': e.droppedMessages ?? 0,
              'tokens': e.estimatedTokens ?? 0,
            }),
          ),
        ];
      case 'run_end':
        return [
          ..._template(t, 'event.finished', 'reason', TextSpan(text: e.finishReason ?? '', style: _mono)),
          TextSpan(text: '${suffix(e.summary)}${suffix(localized(e.error))}'),
        ];
      default:
        return [TextSpan(text: compactJson(e.data))];
    }
  }
}

/// One timeline row: time, event type and summary.
class EventRow extends StatelessWidget {
  const EventRow({super.key, required this.time, required this.event});

  final String time;
  final RunEvent event;

  @override
  Widget build(BuildContext context) {
    final type = event.type;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 8),
      decoration: BoxDecoration(
        color: const Color(0xB80D1627),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: const Color(0x80223352)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 72,
            child: Padding(
              padding: const EdgeInsets.only(top: 2),
              child: Text(time, style: mono(size: 10, color: DiveColors.dim)),
            ),
          ),
          const SizedBox(width: 8),
          SizedBox(
            width: 104,
            child: Padding(
              padding: const EdgeInsets.only(top: 2),
              child: Text(
                type,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: mono(size: 10, color: eventTypeColor(type)),
              ),
            ),
          ),
          const SizedBox(width: 8),
          Expanded(child: EventBody(event)),
        ],
      ),
    );
  }
}
