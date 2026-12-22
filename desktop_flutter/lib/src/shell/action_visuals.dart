import '../i18n/i18n.dart';
import '../models.dart';
import '../run_model.dart';
import 'protocol.dart';

// Port of desktop/src/shared/actionVisuals.ts (formatKeycap lives with the
// overlay widget in popups/overlay_action_item.dart).

/// The overlay visual family for a sidecar tool, or null for tools without one.
OverlayActionKind? overlayActionKindForTool(String? name) => switch ((name ?? '').trim().toLowerCase()) {
      'click' => OverlayActionKind.click,
      'scroll' => OverlayActionKind.scroll,
      'drag' => OverlayActionKind.drag,
      'type' => OverlayActionKind.type,
      'press' => OverlayActionKind.press,
      'open_url' || 'open_app' => OverlayActionKind.open,
      _ => null,
    };

/// The label shown while the action runs: the approval wording, plus the
/// notch count for a scroll.
String overlayActionLabel(String name, Object? input, Map<String, dynamic>? report, DiveLocale locale) {
  final base = describeApprovalAction(name, input, locale).trim();
  final amount = report?['amount'];
  if (name.trim().toLowerCase() == 'scroll' && amount is num && amount > 0) {
    return translate(locale, 'overlay.action.scrollDetail', {'action': base, 'amount': amount.round()});
  }
  return base;
}

/// Whether the `tool_result` of [resultCallId] ends the call [callId]: the call
/// itself, or a step of an `act` call, whose id is `<act call id>-<step>` and
/// which gets no result of its own.
bool isResultOfCall(String resultCallId, String callId) =>
    callId == resultCallId ||
    (callId.startsWith('$resultCallId-') &&
        int.tryParse(callId.substring(resultCallId.length + 1)) != null);

/// The short result a `tool_result` shows on the overlay.
OverlayActionResult classifyOverlayResult(String id, LiveEvent event, DiveLocale locale) {
  OverlayActionResult result(OverlayActionOutcome outcome, String key) =>
      OverlayActionResult(id: id, outcome: outcome, label: translate(locale, key));
  if (event.ok) {
    return event.verdictKind == 'contradicted'
        ? result(OverlayActionOutcome.warning, 'overlay.result.warning')
        : result(OverlayActionOutcome.success, 'overlay.result.success');
  }
  final status = (event.status ?? '').trim().toLowerCase();
  final error = (event.error ?? '').trim().toLowerCase();
  if (status == 'cancelled') {
    return error.contains('user took over')
        ? result(OverlayActionOutcome.takeover, 'overlay.result.takeover')
        : result(OverlayActionOutcome.cancelled, 'overlay.result.cancelled');
  }
  if (error.contains('approval denied') || error.contains('policy denied')) {
    return result(OverlayActionOutcome.error, 'overlay.result.denied');
  }
  if (status == 'rejected' &&
      (error.contains('stale observation') ||
          error.contains('stale_target') ||
          error.contains('stale_element') ||
          error.contains('screen changed') ||
          error.contains('window geometry changed') ||
          error.contains('active window changed'))) {
    return result(OverlayActionOutcome.error, 'overlay.result.stale');
  }
  if (status == 'rejected') return result(OverlayActionOutcome.error, 'overlay.result.rejected');
  return result(OverlayActionOutcome.error, 'overlay.result.failed');
}
