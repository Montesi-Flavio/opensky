import 'dart:convert';
import 'dart:math' as math;

import 'models.dart';

// Port of desktop/src/shared/runModel.ts: turns raw run events into readable
// steps ("Clicked", "Typed "hello"", ...).

/// `planned` marks a tool call of a dry-run preview that was not executed.
enum StepStatus { active, waiting, planned, done, failed, denied, stopped }

class StepFrame {
  const StepFrame({required this.path, this.frameId, this.width, this.height});

  final String path;
  final String? frameId;
  final int? width;
  final int? height;
}

class StepApproval {
  StepApproval({required this.requestId, required this.state, this.reason});

  final String requestId;

  /// `pending`, `allowed` or `denied`.
  String state;
  String? reason;
}

class StepOutput {
  const StepOutput({this.ok, this.text, this.error});

  final bool? ok;
  final String? text;
  final String? error;
}

class RunStep {
  RunStep({
    required this.id,
    required this.index,
    required this.toolName,
    required this.title,
    required this.activeTitle,
    required this.status,
    this.input,
    this.startedAt,
    this.dryRun = false,
    this.planned = false,
  });

  final String id;
  final int index;
  final String toolName;
  final String title;
  final String activeTitle;
  StepStatus status;
  final Object? input;
  StepOutput? output;
  int? startedAt;
  int? endedAt;
  int? durationMs;
  int? waitedMs;
  StepApproval? approval;
  StepFrame? frame;
  final bool dryRun;
  final bool planned;
  final List<RunEvent> rawEvents = [];

  bool get isRunning => status == StepStatus.active || status == StepStatus.waiting;
  String get displayTitle => isRunning ? activeTitle : title;
}

class RunNotice {
  const RunNotice(this.kind, this.text);

  final String kind;
  final String text;
}

class RunProgress {
  const RunProgress({
    required this.status,
    required this.plan,
    required this.steps,
    required this.notices,
    required this.frames,
    this.prompt,
    this.startedAt,
    this.endedAt,
    this.finishReason,
    this.summary,
    this.error,
    this.currentStep,
    this.dryRun = false,
    this.plannedCount,
  });

  final String? prompt;

  /// `idle`, `running`, `done`, `error` or `stopped`.
  final String status;
  final List<String> plan;
  final List<RunStep> steps;
  final List<RunNotice> notices;
  final List<StepFrame> frames;
  final int? startedAt;
  final int? endedAt;
  final String? finishReason;
  final String? summary;
  final String? error;
  final RunStep? currentStep;

  /// Set for a dry-run preview; [plannedCount] is then its planned actions.
  final bool dryRun;
  final int? plannedCount;
}

class RunEventRecord {
  const RunEventRecord(this.event, {this.receivedAt});

  final RunEvent event;

  /// Milliseconds since epoch, used when the event has no timestamp.
  final int? receivedAt;
}

Map<String, dynamic>? _recordOf(Object? input) {
  if (input is String) {
    try {
      final decoded = jsonDecode(input);
      return decoded is Map ? asJsonMap(decoded) : null;
    } on FormatException {
      return null;
    }
  }
  return input is Map ? asJsonMap(input) : null;
}

String? _str(Object? value) => value is String ? value : null;

num? _num(Object? value) => value is num && value.isFinite ? value : null;

List<String> _strList(Object? value) => value is List
    ? [
        for (final item in value)
          if (item is String && item.trim().isNotEmpty) item,
      ]
    : const [];

String _compact(String value, [int max = 48]) {
  final cleaned = value.replaceAll(RegExp(r'\s+'), ' ').trim();
  return cleaned.length > max ? '${cleaned.substring(0, max - 1)}…' : cleaned;
}

const _keyNames = {
  'control': 'Ctrl',
  'ctrl': 'Ctrl',
  'shift': 'Shift',
  'alt': 'Alt',
  'option': 'Alt',
  'escape': 'Esc',
  'esc': 'Esc',
  'return': 'Enter',
  'enter': 'Enter',
  'tab': 'Tab',
  'space': 'Space',
  'backspace': 'Backspace',
  'delete': 'Delete',
  'del': 'Delete',
  'up': 'Up',
  'down': 'Down',
  'left': 'Left',
  'right': 'Right',
  'command': 'Cmd',
  'cmd': 'Cmd',
  'meta': 'Meta',
  'win': 'Win',
  'primary': 'Ctrl',
};

String _normalizeKey(String key) {
  final normalized = key.trim().toLowerCase();
  final named = _keyNames[normalized];
  if (named != null) return named;
  if (normalized.length <= 1) return normalized.toUpperCase();
  return normalized[0].toUpperCase() + normalized.substring(1);
}

String _displayUrl(String? raw) {
  final value = (raw ?? '').trim();
  if (value.isEmpty) return 'a link';
  final uri = Uri.tryParse(value);
  if (uri == null || !uri.hasScheme || uri.host.isEmpty) return _compact(value);
  final host = uri.hasPort ? '${uri.host}:${uri.port}' : uri.host;
  final path = uri.path == '/' ? '' : uri.path;
  return _compact('$host$path');
}

String _displayPath(String? raw) {
  final value = (raw ?? '').trim();
  if (value.isEmpty) return 'an app';
  final parts = value.split(RegExp(r'[\\/]')).where((part) => part.isNotEmpty).toList();
  return _compact(parts.isEmpty ? value : parts.last);
}

String _keysLabel(Map<String, dynamic>? record) =>
    _strList(record?['keys']).take(4).map(_normalizeKey).join('+');

/// Human-readable title of a tool call, e.g. `Typing "hello"…` / `Typed "hello"`.
String describeToolCall(String name, Object? input, {required bool active}) {
  final tool = (name.isEmpty ? 'tool' : name).trim().toLowerCase();
  final record = _recordOf(input);
  String pick(String activeText, String pastText) => active ? activeText : pastText;

  switch (tool) {
    case 'observe':
      return pick('Looking at the screen…', 'Looked at the screen');
    case 'observe_region':
      return pick('Looking closer…', 'Looked closer');
    case 'click':
      final button = (_str(record?['button']) ?? 'left').trim().toLowerCase();
      final count = _num(record?['count']) ?? 1;
      if (count == 2) return pick('Double-clicking…', 'Double-clicked');
      if (button == 'right') return pick('Right-clicking…', 'Right-clicked');
      if (button == 'middle') return pick('Middle-clicking…', 'Middle-clicked');
      return pick('Clicking…', 'Clicked');
    case 'type':
      final text = _compact(_str(record?['text']) ?? '');
      if (text.isEmpty) return pick('Typing…', 'Typed');
      return pick('Typing "$text"…', 'Typed "$text"');
    case 'press':
      final keys = _keysLabel(record);
      if (keys.isEmpty) return pick('Pressing keys…', 'Pressed keys');
      return pick('Pressing $keys…', 'Pressed $keys');
    case 'scroll':
      final direction = _compact(_str(record?['direction']) ?? '', 16).toLowerCase();
      if (direction.isEmpty) return pick('Scrolling…', 'Scrolled');
      return pick('Scrolling $direction…', 'Scrolled $direction');
    case 'drag':
      return pick('Dragging…', 'Dragged');
    case 'open_url':
      final target = _displayUrl(_str(record?['url']));
      return pick('Opening $target…', 'Opened $target');
    case 'open_app':
      final target = _displayPath(_str(record?['path']));
      return pick('Opening $target…', 'Opened $target');
    case 'wait_for_change':
      return pick('Waiting for the screen to change…', 'Waited for the screen to change');
    case 'plan':
      return pick('Updating the plan…', 'Updated the plan');
    case 'mark':
      final label = _compact(_str(record?['label']) ?? '', 32);
      if (label.isEmpty) return pick('Marking the screen…', 'Marked the screen');
      return pick('Marking "$label"…', 'Marked "$label"');
    case 'done':
      final summary = _compact(_str(record?['summary']) ?? '');
      if (active) return 'Finishing…';
      return summary.isEmpty ? 'Finished' : 'Finished — $summary';
    case 'fail':
      final reason = _compact(_str(record?['reason']) ?? '');
      if (active) return 'Reporting a problem…';
      return reason.isEmpty ? 'Reported a problem' : 'Reported a problem — $reason';
    default:
      final label = name.isEmpty ? 'tool' : name;
      return pick('Running $label…', 'Ran $label');
  }
}

/// What an approval asks to do, e.g. `Type "hello"` or `Press Ctrl+S`.
String describeApprovalAction(String name, Object? input) {
  final tool = (name.isEmpty ? 'tool' : name).trim().toLowerCase();
  final record = _recordOf(input);
  switch (tool) {
    case 'observe':
      return 'Look at the screen';
    case 'observe_region':
      return 'Look closer';
    case 'click':
      final button = (_str(record?['button']) ?? 'left').trim().toLowerCase();
      final count = _num(record?['count']) ?? 1;
      if (count == 2) return 'Double-click';
      if (button == 'right') return 'Right-click';
      if (button == 'middle') return 'Middle-click';
      return 'Click';
    case 'type':
      final text = _compact(_str(record?['text']) ?? '');
      return text.isEmpty ? 'Type' : 'Type "$text"';
    case 'press':
      final keys = _keysLabel(record);
      return keys.isEmpty ? 'Press keys' : 'Press $keys';
    case 'scroll':
      final direction = _compact(_str(record?['direction']) ?? '', 16).toLowerCase();
      return direction.isEmpty ? 'Scroll' : 'Scroll $direction';
    case 'drag':
      return 'Drag';
    case 'open_url':
      return 'Open ${_displayUrl(_str(record?['url']))}';
    case 'open_app':
      return 'Open ${_displayPath(_str(record?['path']))}';
    case 'wait_for_change':
      return 'Wait for the screen to change';
    case 'plan':
      return 'Update the plan';
    case 'mark':
      final label = _compact(_str(record?['label']) ?? '', 32);
      return label.isEmpty ? 'Mark the screen' : 'Mark "$label"';
    case 'done':
      return 'Finish';
    case 'fail':
      return 'Report a problem';
    default:
      return 'Run ${name.isEmpty ? 'tool' : name}';
  }
}

int? _eventTime(RunEventRecord record) {
  final timestamp = record.event.timestamp;
  if (timestamp != null && timestamp.isNotEmpty) {
    final parsed = DateTime.tryParse(timestamp);
    if (parsed != null) return parsed.millisecondsSinceEpoch;
  }
  return record.receivedAt;
}

String _trimmedOr(String? value, String fallback) {
  final trimmed = value?.trim() ?? '';
  return trimmed.isEmpty ? fallback : trimmed;
}

RunProgress buildRunProgress(List<RunEventRecord> records, {String? prompt}) {
  final steps = <RunStep>[];
  final stepsById = <String, RunStep>{};
  final approvalSteps = <String, (String, int?)>{};
  final frames = <StepFrame>[];
  final notices = <RunNotice>[];
  var plan = <String>[];

  var status = records.isEmpty ? 'idle' : 'running';
  int? startedAt;
  int? endedAt;
  String? finishReason;
  String? summary;
  String? error;
  var runEnded = false;
  String? openStepId;
  var dryRun = false;
  var plannedCount = 0;

  RunStep addStep(
    String id,
    String name,
    Object? input,
    int? time, {
    bool planned = false,
    bool dryRunStep = false,
  }) {
    final plannedTitle = planned ? describePlannedTool(name, input) : '';
    final step = RunStep(
      id: id,
      index: steps.length + 1,
      toolName: name,
      title: planned ? plannedTitle : describeToolCall(name, input, active: false),
      activeTitle: planned ? plannedTitle : describeToolCall(name, input, active: true),
      status: planned ? StepStatus.planned : StepStatus.active,
      input: input,
      startedAt: time,
      dryRun: dryRunStep || planned,
      planned: planned,
    );
    steps.add(step);
    stepsById[id] = step;
    openStepId = planned ? null : id;
    return step;
  }

  RunStep? openStep() {
    final current = openStepId == null ? null : stepsById[openStepId];
    if (current != null && current.isRunning) return current;
    for (final step in steps.reversed) {
      if (step.isRunning) return step;
    }
    return null;
  }

  RunStep? lastWithTool(String tool) {
    for (final step in steps.reversed) {
      if (step.toolName.toLowerCase() == tool) return step;
    }
    return null;
  }

  for (var index = 0; index < records.length; index++) {
    final record = records[index];
    final event = record.event;
    final time = _eventTime(record);
    startedAt ??= time;

    switch (event.type) {
      case 'tool_call':
        final planned = event.planned;
        if (event.dryRun || planned) dryRun = true;
        if (planned) plannedCount++;
        final step = addStep(
          _trimmedOr(event.toolCallId, 'step-$index'),
          _trimmedOr(event.name, 'tool'),
          event.input,
          time,
          planned: planned,
          dryRunStep: event.dryRun,
        );
        step.rawEvents.add(event);
        status = 'running';
      case 'frame':
        final frame = StepFrame(
          path: event.path ?? '',
          frameId: event.frameId,
          width: event.width,
          height: event.height,
        );
        if (frame.path.isNotEmpty) frames.add(frame);
        final step = openStep();
        if (step != null) {
          step.frame = frame;
          step.rawEvents.add(event);
        }
      case 'approval_request':
        final step = (event.toolCallId != null ? stepsById[event.toolCallId] : null) ??
            openStep() ??
            addStep(
              _trimmedOr(event.toolCallId, 'approval-$index'),
              (event.name ?? '').isEmpty ? 'tool' : event.name!,
              null,
              time,
            );
        step.rawEvents.add(event);
        step.status = StepStatus.waiting;
        final requestId = _trimmedOr(event.requestId, 'approval-$index');
        step.approval = StepApproval(requestId: requestId, state: 'pending', reason: event.reason);
        approvalSteps[requestId] = (step.id, time);
        status = 'running';
      case 'approval_resolved':
        final pending = event.requestId != null ? approvalSteps[event.requestId] : null;
        final step = pending != null ? stepsById[pending.$1] : openStep();
        if (step != null) {
          step.rawEvents.add(event);
          final waitedFrom = pending?.$2;
          if (waitedFrom != null && time != null) {
            step.waitedMs = math.max(0, time - waitedFrom);
          }
          final allowed = event.allowed == true;
          final approval = step.approval ??
              StepApproval(requestId: event.requestId ?? '', state: 'pending');
          approval.state = allowed ? 'allowed' : 'denied';
          if (event.reason != null && event.reason!.isNotEmpty) approval.reason = event.reason;
          step.approval = approval;
          step.status = allowed ? StepStatus.active : StepStatus.denied;
          if (!allowed && step.id == openStepId) openStepId = null;
        }
      case 'tool_result':
        final id = _trimmedOr(event.toolCallId, 'result-$index');
        final step = stepsById[id] ??
            addStep(id, (event.name ?? '').isEmpty ? 'tool' : event.name!, null, time);
        step.rawEvents.add(event);
        step.output = StepOutput(ok: event.ok, text: event.text, error: event.error);
        step.endedAt = time;
        final started = step.startedAt;
        if (started != null && time != null) {
          step.durationMs = math.max(0, time - started);
        }
        final errorText = (event.error ?? '').toLowerCase();
        if (step.planned || event.planned) {
          step.status = StepStatus.planned;
        } else if (event.ok == false) {
          step.status = step.approval?.state == 'denied' ||
                  errorText.contains('approval denied') ||
                  errorText.contains('policy denied')
              ? StepStatus.denied
              : StepStatus.failed;
        } else {
          step.status = StepStatus.done;
        }
        if (step.id == openStepId) openStepId = null;
      case 'plan_updated':
        plan = [...?event.items];
        lastWithTool('plan')?.rawEvents.add(event);
      case 'mark':
        final markStep = lastWithTool('mark');
        if (markStep != null) {
          markStep.rawEvents.add(event);
        } else {
          final label = event.label;
          notices.add(RunNotice(
            'mark',
            label != null && label.isNotEmpty ? 'Marked $label' : 'Marked the screen',
          ));
        }
      case 'guard':
        final reason = (event.reason ?? '').isEmpty ? 'guard' : event.reason!;
        final detail = event.text?.trim() ?? '';
        notices.add(RunNotice('guard', detail.isNotEmpty ? '$reason · $detail' : reason));
      case 'context_compacted':
        notices.add(RunNotice(
          'context_compacted',
          'Context compacted · dropped ${event.droppedMessages ?? 0} messages',
        ));
      case 'run_end':
        runEnded = true;
        final reason = event.finishReason ?? '';
        finishReason = reason.isEmpty ? null : reason;
        summary = event.summary;
        error = event.error;
        if (event.dryRun) dryRun = true;
        final count = event.plannedCount;
        if (count != null) plannedCount = count;
        status = switch (reason) {
          'done' => 'done',
          'stopped' => 'stopped',
          _ => 'error',
        };
        endedAt = time;
        final terminal = switch (reason) {
          'done' => StepStatus.done,
          'stopped' => StepStatus.stopped,
          _ => StepStatus.failed,
        };
        RunStep? lastOpen;
        for (final step in steps.reversed) {
          if (step.isRunning) {
            lastOpen = step;
            break;
          }
        }
        for (final step in steps) {
          if (step.isRunning) {
            step.status = terminal;
            if (identical(step, lastOpen)) step.rawEvents.add(event);
          }
        }
    }
  }

  if (records.isNotEmpty && !runEnded) status = 'running';
  RunStep? currentStep;
  for (final step in steps.reversed) {
    if (step.isRunning) {
      currentStep = step;
      break;
    }
  }

  return RunProgress(
    prompt: prompt,
    status: status,
    plan: plan,
    steps: steps,
    notices: notices,
    frames: frames,
    startedAt: startedAt,
    endedAt: endedAt,
    finishReason: finishReason,
    summary: summary,
    error: error,
    currentStep: currentStep,
    dryRun: dryRun,
    plannedCount: dryRun ? plannedCount : null,
  );
}

/// "Would click (500, 300)" for a tool call a dry run planned.
String describePlannedTool(String name, Object? input) {
  final action = describeApprovalAction(name, input);
  return action.isEmpty ? 'Would $name' : 'Would ${action[0].toLowerCase()}${action.substring(1)}';
}

String formatStepDuration(int? ms) {
  if (ms == null || ms < 0) return '—';
  if (ms < 1000) return '${ms}ms';
  return '${(ms / 1000).toStringAsFixed(1)}s';
}
