import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../app_controller.dart';
import '../desktop_actions.dart' as actions;
import '../models.dart';
import '../run_model.dart';
import '../settings.dart';
import '../settings_meta.dart';
import '../shell/protocol.dart' show ConsoleSection;
import '../shell/shell_controller.dart' show ConsoleCommand, ConsoleNavigate, ConsoleTaskStarted;
import '../theme.dart';
import '../ui/widgets.dart';
import 'console_format.dart';
import 'console_sidebar.dart';
import 'console_widgets.dart';
import 'settings_view.dart';
import 'task_detail.dart';

// Port of desktop/src/renderer/App.tsx (UI-3 Console).

typedef ConfirmAction = Future<void> Function(String requestId, bool allow);

class ConsolePage extends StatefulWidget {
  const ConsolePage({
    super.key,
    required this.app,
    required this.commands,
    required this.confirm,
    required this.saveSettings,
    this.openDataFolder,
    this.openOnboarding,
    this.openExternal,
    this.pttSupported = true,
  });

  final AppController app;
  final Stream<ConsoleCommand> commands;
  final ConfirmAction confirm;
  final SaveSettings saveSettings;
  final Future<void> Function()? openDataFolder;
  final VoidCallback? openOnboarding;
  final Future<void> Function(String url)? openExternal;
  final bool pttSupported;

  @override
  State<ConsolePage> createState() => ConsolePageState();
}

@visibleForTesting
class ConsolePageState extends State<ConsolePage> {
  bool _settingsOpen = false;
  TaskSelection? _selection;
  List<RunMeta> _runs = const [];
  bool _runsLoading = true;
  String? _runsError;
  final _search = TextEditingController();
  final _searchFocus = FocusNode();
  RunDetail? _historyDetail;
  bool _historyLoading = false;
  String? _historyError;
  int _detailEpoch = 0;
  int _historyRequest = 0;
  SettingsSnapshot? _settingsSnapshot;
  SettingsGroup _settingsGroup = SettingsGroup.general;
  List<SettingsGroup> _dirtyGroups = const [];
  bool _confirmClear = false;
  bool _clearing = false;
  String? _error;
  final Set<String> _confirming = {};
  int _lastEntryId = 0;
  Timer? _ticker;
  Timer? _runsRefresh;
  StreamSubscription<ConsoleCommand>? _commands;
  bool _wasAlive = false;

  AppController get _app => widget.app;

  TaskSelection? get selection => _selection;

  @override
  void initState() {
    super.initState();
    _app.addListener(_onApp);
    _search.addListener(() => setState(() {}));
    _commands = widget.commands.listen(_onCommand);
    _lastEntryId = _app.timeline.lastOrNull?.id ?? 0;
    _wasAlive = _app.sidecarAlive;
    unawaited(_refreshRuns());
  }

  @override
  void dispose() {
    _app.removeListener(_onApp);
    unawaited(_commands?.cancel());
    _ticker?.cancel();
    _runsRefresh?.cancel();
    _search.dispose();
    _searchFocus.dispose();
    super.dispose();
  }

  void _onApp() {
    if (!mounted) return;
    // The engine restarts after every settings save, including saves made by
    // the setup guide, so reload what Settings shows too.
    final alive = _app.sidecarAlive;
    final cameOnline = alive && !_wasAlive;
    if (cameOnline) _settingsSnapshot = _app.settingsSnapshot;
    _wasAlive = alive;
    // Reload the run list after a run ends, and when the runtime comes online
    // (the list may have been requested while it was still starting).
    var reloadRuns = cameOnline;
    for (final entry in _app.timeline.reversed) {
      if (entry.id <= _lastEntryId) break;
      if (entry.event.type == 'run_end') reloadRuns = true;
    }
    _lastEntryId = _app.timeline.lastOrNull?.id ?? _lastEntryId;
    if (reloadRuns) {
      _runsRefresh?.cancel();
      _runsRefresh = Timer(const Duration(milliseconds: 200), () => unawaited(_refreshRuns()));
    }
    if (_app.isRunning && _ticker == null) {
      _ticker = Timer.periodic(const Duration(seconds: 1), (_) => setState(() {}));
    } else if (!_app.isRunning) {
      _ticker?.cancel();
      _ticker = null;
    }
    setState(_reconcileSelection);
  }

  Future<List<RunMeta>?> _refreshRuns() async {
    setState(() {
      _runsLoading = true;
      _runsError = null;
    });
    try {
      final runs = await _app.listRuns(limit: 100);
      if (!mounted) return null;
      setState(() {
        _runs = runs;
        _reconcileSelection();
      });
      return runs;
    } on Object catch (err) {
      if (mounted) setState(() => _runsError = '$err');
      return null;
    } finally {
      if (mounted) {
        setState(() {
          _runsLoading = false;
          _reconcileSelection();
        });
      }
    }
  }

  void _onCommand(ConsoleCommand command) {
    switch (command) {
      case ConsoleTaskStarted():
        _search.clear();
        setState(() {
          _settingsOpen = false;
          _error = null;
          _historyDetail = null;
          _historyError = null;
          _select(const LiveSelection());
        });
        unawaited(_refreshRuns());
      case ConsoleNavigate(section: ConsoleSection.settings):
        _openSettings();
      case ConsoleNavigate(section: ConsoleSection.history):
        setState(() => _detailEpoch++);
        unawaited(_openHistory());
      case ConsoleNavigate(section: ConsoleSection.task):
        setState(() {
          _detailEpoch++;
          _settingsOpen = false;
          _dirtyGroups = const [];
          if (_app.hasLive) _select(const LiveSelection());
        });
        unawaited(_refreshRuns());
    }
  }

  Future<void> _openHistory() async {
    _search.clear();
    setState(() {
      _settingsOpen = false;
      _dirtyGroups = const [];
      _error = null;
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _searchFocus.requestFocus();
    });
    final list = await _refreshRuns();
    if (list == null || !mounted) return;
    final liveSaved = _liveRunMatch()?.runId;
    final candidate = list.where((run) => run.runId != liveSaved).firstOrNull;
    setState(() {
      if (candidate != null) {
        _select(HistorySelection(candidate.runId));
      } else if (_app.hasLive) {
        _select(const LiveSelection());
      } else if (list.isNotEmpty) {
        _select(HistorySelection(list.first.runId));
      } else {
        _select(null);
      }
    });
  }

  void _openSettings() {
    setState(() {
      _settingsOpen = true;
      _dirtyGroups = const [];
      _settingsSnapshot = _app.settingsSnapshot;
    });
  }

  void _leaveSettings() => setState(() {
        _settingsOpen = false;
        _dirtyGroups = const [];
      });

  /// Changes the selection and loads a history run's detail.
  void _select(TaskSelection? next) {
    if (next == _selection) return;
    _selection = next;
    if (next is HistorySelection) {
      unawaited(_loadHistory(next.runId));
    } else {
      _historyRequest++;
      _historyDetail = null;
      _historyLoading = false;
      _historyError = null;
    }
  }

  Future<void> _loadHistory(String runId) async {
    final request = ++_historyRequest;
    _historyLoading = true;
    _historyError = null;
    _historyDetail = null;
    try {
      final detail = await _app.getRun(runId);
      if (!mounted || request != _historyRequest) return;
      setState(() => _historyDetail = detail);
    } on Object catch (err) {
      if (mounted && request == _historyRequest) setState(() => _historyError = '$err');
    } finally {
      if (mounted && request == _historyRequest) setState(() => _historyLoading = false);
    }
  }

  void _reconcileSelection() {
    final hasLive = _app.hasLive;
    final visible = _visibleRuns();
    if (_selection is LiveSelection && !hasLive) {
      _select(visible.isEmpty ? null : HistorySelection(visible.first.runId));
      return;
    }
    if (_selection == null && !hasLive && !_runsLoading && visible.isNotEmpty) {
      _select(HistorySelection(visible.first.runId));
    }
  }

  int? _liveStartMs() {
    if (_app.activeTaskId == null || _app.timeline.isEmpty) return null;
    final first = _app.timeline.first;
    return DateTime.tryParse(first.event.timestamp ?? '')?.millisecondsSinceEpoch ?? first.receivedAt;
  }

  RunMeta? _liveRunMatch() {
    final taskId = _app.activeTaskId;
    if (!_app.hasLive || taskId == null) return null;
    final prompt = _app.taskPrompt.trim();
    final liveStart = _liveStartMs();
    return _runs.where((run) {
      if (run.taskId != taskId) return false;
      if (prompt.isNotEmpty && run.text.trim() != prompt) return false;
      final started = DateTime.tryParse(run.startedAt ?? '')?.millisecondsSinceEpoch;
      if (liveStart != null && started != null && (started - liveStart).abs() >= 15000) return false;
      return true;
    }).firstOrNull;
  }

  List<RunMeta> _visibleRuns() {
    final match = _liveRunMatch();
    return match == null ? _runs : _runs.where((run) => run.runId != match.runId).toList();
  }

  Future<void> _confirm(String requestId, bool allow) async {
    setState(() {
      _confirming.add(requestId);
      _error = null;
    });
    try {
      await widget.confirm(requestId, allow);
    } on Object catch (err) {
      if (mounted) setState(() => _error = '$err');
    } finally {
      if (mounted) setState(() => _confirming.remove(requestId));
    }
  }

  Future<void> _clearHistory() async {
    setState(() {
      _clearing = true;
      _error = null;
    });
    try {
      await _app.clearRuns();
      if (!mounted) return;
      setState(() {
        _runs = const [];
        _confirmClear = false;
        _historyDetail = null;
        if (_selection is HistorySelection) {
          _select(_app.hasLive ? const LiveSelection() : null);
        }
      });
    } on Object catch (err) {
      if (mounted) {
        setState(() {
          _error = '$err';
          _confirmClear = false;
        });
      }
    } finally {
      if (mounted) setState(() => _clearing = false);
    }
  }

  void _onSettingsSaved() {
    setState(() {
      _settingsSnapshot = _app.settingsSnapshot;
      _error = null;
      if (_selection is LiveSelection) _select(null);
    });
    unawaited(_refreshRuns());
  }

  KeyEventResult _onKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    if (event.logicalKey == LogicalKeyboardKey.escape && _settingsOpen) {
      _leaveSettings();
      return KeyEventResult.handled;
    }
    final typing = FocusManager.instance.primaryFocus?.context
            ?.findAncestorStateOfType<EditableTextState>() !=
        null;
    final modifiers = HardwareKeyboard.instance.isControlPressed ||
        HardwareKeyboard.instance.isAltPressed ||
        HardwareKeyboard.instance.isMetaPressed;
    if (event.character == '/' && !_settingsOpen && !typing && !modifiers) {
      _searchFocus.requestFocus();
      _search.selection = TextSelection(baseOffset: 0, extentOffset: _search.text.length);
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  @override
  Widget build(BuildContext context) {
    final app = _app;
    final hasLive = app.hasLive;
    final records = [for (final entry in app.timeline) RunEventRecord(entry.event, receivedAt: entry.receivedAt)];
    final liveProgress = buildRunProgress(records, prompt: app.taskPrompt);
    final liveStartMs = _liveStartMs();
    final liveStarted = liveProgress.startedAt ?? liveStartMs;
    final liveEnded = liveProgress.endedAt ??
        (app.isRunning ? DateTime.now().millisecondsSinceEpoch : app.timeline.lastOrNull?.receivedAt);
    final liveDuration = liveStarted != null && liveEnded != null
        ? formatDurationMs(math.max(0, liveEnded - liveStarted))
        : '—';
    final liveMatch = _liveRunMatch();
    final visibleRuns = _visibleRuns();
    final liveStatus = liveStatusInfo(app.taskState);
    final pendingLive = app.isRunning && app.taskState == SidecarState.idle;

    return Focus(
      autofocus: true,
      onKeyEvent: _onKey,
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SizedBox(
            width: MediaQuery.sizeOf(context).width <= 1040 ? 232 : 272,
            child: ConsoleSidebar(
              settingsOpen: _settingsOpen,
              activeSettingsGroup: _settingsGroup,
              dirtyGroups: _dirtyGroups,
              onSelectGroup: (group) => setState(() => _settingsGroup = group),
              onBackToTasks: _leaveSettings,
              onOpenSettings: _openSettings,
              sidecarAlive: app.sidecarAlive,
              sidecarMessage: app.sidecarMessage,
              voiceState: app.voiceState,
              config: app.config,
              liveTask: hasLive
                  ? SidebarLiveTask(
                      prompt: app.taskPrompt,
                      statusLabel: pendingLive ? 'working' : liveStatus.sidebar,
                      statusClass: pendingLive ? 'working' : liveStatus.cls,
                      duration: liveDuration,
                      running: app.isRunning,
                    )
                  : null,
              selection: _selection,
              onSelectLive: () => setState(() {
                _select(const LiveSelection());
                _error = null;
              }),
              onSelectRun: (runId) => setState(() {
                _select(HistorySelection(runId));
                _error = null;
              }),
              runs: visibleRuns,
              savedRunsCount: _runs.length,
              runsLoading: _runsLoading,
              runsError: _runsError,
              onRetryRuns: () => unawaited(_refreshRuns()),
              search: _search,
              searchFocus: _searchFocus,
              confirmClear: _confirmClear,
              clearing: _clearing,
              onRequestClear: () => setState(() => _confirmClear = true),
              onCancelClear: () => setState(() => _confirmClear = false),
              onConfirmClear: () => unawaited(_clearHistory()),
            ),
          ),
          Expanded(
            child: _settingsOpen
                ? SettingsView(
                    snapshot: _settingsSnapshot ?? app.settingsSnapshot,
                    activeGroup: _settingsGroup,
                    dataDir: app.dataDir,
                    sidecarAlive: app.sidecarAlive,
                    running: app.isRunning,
                    voiceBusy: app.voiceBusy,
                    config: app.config,
                    pttSupported: widget.pttSupported,
                    onDirtyGroupsChange: (groups) => setState(() => _dirtyGroups = groups),
                    onSave: widget.saveSettings,
                    onSaved: _onSettingsSaved,
                    checkModel: app.checkModel,
                    openDataFolder: widget.openDataFolder ?? () => actions.openDataFolder(app.dataDir),
                    openOnboarding: widget.openOnboarding,
                    openExternal: widget.openExternal,
                  )
                : Padding(
                    padding: const EdgeInsets.fromLTRB(20, 18, 20, 20),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 12)],
                        Expanded(
                          child: _taskView(
                            hasLive: hasLive,
                            liveDuration: liveDuration,
                            liveStarted: liveStarted,
                            liveStatus: liveStatus,
                            liveSavedRunId: liveMatch?.runId,
                          ),
                        ),
                      ],
                    ),
                  ),
          ),
        ],
      ),
    );
  }

  Widget _taskView({
    required bool hasLive,
    required String liveDuration,
    required int? liveStarted,
    required ({String header, String sidebar, String cls}) liveStatus,
    required String? liveSavedRunId,
  }) {
    final app = _app;
    final selection = _selection;
    if (selection is HistorySelection) {
      if (_historyError != null) {
        return Center(child: ErrorBanner(_historyError!));
      }
      final meta = _historyDetail?.meta;
      final status = meta == null ? (label: 'loading', cls: 'idle') : historyStatus(meta);
      return TaskDetail(
        key: ValueKey('history:${selection.runId}:$_detailEpoch'),
        header: TaskDetailHeader(
          prompt: meta?.text ?? '',
          status: status.label,
          statusClass: status.cls,
          duration: meta == null ? '—' : historyDuration(meta),
          startedAt: meta == null ? null : formatStarted(DateTime.tryParse(meta.startedAt ?? '')),
          runtime: meta == null ? null : '${meta.mode ?? '—'} / ${meta.model ?? '—'}',
          policy: meta?.policy,
          runId: meta?.runId,
          taskId: meta?.taskId,
        ),
        events: [
          for (final event in _historyDetail?.events ?? const <RunEvent>[])
            TaskDetailEvent(event, timeLabel: formatEventTime(event)),
        ],
        dataDir: app.dataDir,
        savedRunId: selection.runId,
        loading: _historyLoading || _historyDetail == null,
        emptyStepsText: 'No readable steps in this run.',
        canReplay: true,
      );
    }
    if (selection is LiveSelection && hasLive) {
      final config = app.config;
      return TaskDetail(
        key: ValueKey('live:${app.activeTaskId ?? 'pending'}:$_detailEpoch'),
        header: TaskDetailHeader(
          prompt: app.taskPrompt,
          status: liveStatus.header,
          statusClass: liveStatus.cls,
          duration: liveDuration,
          startedAt: liveStarted == null
              ? null
              : formatStarted(DateTime.fromMillisecondsSinceEpoch(liveStarted)),
          runtime: config == null ? null : '${config.mode} / ${config.model}',
          policy: config?.policy,
          taskId: app.activeTaskId,
        ),
        events: [
          for (final entry in app.timeline)
            TaskDetailEvent(entry.event, receivedAt: entry.receivedAt, timeLabel: entry.time),
        ],
        dataDir: app.dataDir,
        savedRunId: liveSavedRunId,
        approvals: app.approvals.isEmpty ? null : _approvalStack(),
        autoScrollRaw: true,
      );
    }
    return const _TasksEmpty();
  }

  Widget _approvalStack() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final approval in _app.approvals.values) ...[
          _ApprovalCard(
            approval: approval,
            busy: _confirming.contains(approval.requestId),
            onDecision: (allow) {
              final id = approval.requestId;
              if (id != null) unawaited(_confirm(id, allow));
            },
          ),
          const SizedBox(height: 10),
        ],
      ],
    );
  }
}

class _ApprovalCard extends StatelessWidget {
  const _ApprovalCard({required this.approval, required this.busy, required this.onDecision});

  final RunEvent approval;
  final bool busy;
  final ValueChanged<bool> onDecision;

  @override
  Widget build(BuildContext context) {
    final input = const JsonEncoder.withIndent('  ').convert(approval.input ?? const {});
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: cardDecoration(
        gradient: const LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [Color(0xEB3A2C0F), Color(0xF01C180F)],
        ),
        border: const Color(0x73FBBF24),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                decoration: BoxDecoration(
                  color: DiveColors.amber,
                  borderRadius: BorderRadius.circular(999),
                ),
                child: const Text(
                  'REVIEW REQUIRED',
                  style: TextStyle(
                    fontSize: 10,
                    fontWeight: FontWeight.w800,
                    letterSpacing: 1,
                    color: Color(0xFF451A03),
                  ),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  describeApprovalAction(approval.name ?? '', approval.input),
                  style: mono(size: 12, color: DiveColors.eventType, weight: FontWeight.w600),
                ),
              ),
            ],
          ),
          if ((approval.reason ?? '').isNotEmpty) ...[
            const SizedBox(height: 8),
            Text(approval.reason!, style: const TextStyle(fontSize: 12, color: Color(0xFFFDE68A))),
          ],
          const SizedBox(height: 8),
          Container(
            constraints: const BoxConstraints(maxHeight: 120),
            padding: const EdgeInsets.all(10),
            decoration: BoxDecoration(
              color: const Color(0x4D000000),
              borderRadius: BorderRadius.circular(10),
            ),
            child: SingleChildScrollView(
              child: SelectableText(input, style: mono(size: 11, color: const Color(0xFFFEF3C7))),
            ),
          ),
          const SizedBox(height: 10),
          Row(
            mainAxisAlignment: MainAxisAlignment.end,
            children: [
              ConsoleButton(
                label: 'Allow',
                kind: ConsoleButtonKind.primary,
                onPressed: busy ? null : () => onDecision(true),
              ),
              const SizedBox(width: 8),
              ConsoleButton(
                label: 'Deny',
                kind: ConsoleButtonKind.danger,
                onPressed: busy ? null : () => onDecision(false),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _TasksEmpty extends StatelessWidget {
  const _TasksEmpty();

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(32),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 44,
              height: 44,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                gradient: const LinearGradient(
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                  colors: [DiveColors.accent, Color(0xFFA7F3D0)],
                ),
                borderRadius: BorderRadius.circular(14),
                boxShadow: const [
                  BoxShadow(color: Color(0x332DD4BF), blurRadius: 28, offset: Offset(0, 10)),
                ],
              ),
              child: const Text(
                '↗',
                style: TextStyle(fontSize: 22, fontWeight: FontWeight.w700, color: Color(0xFF052E2B)),
              ),
            ),
            const SizedBox(height: 12),
            const Text(
              'No task selected',
              style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700, color: DiveColors.text),
            ),
            const SizedBox(height: 8),
            ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 420),
              child: const Text.rich(
                TextSpan(children: [
                  TextSpan(text: 'Start a task from the Dive Bar with text or voice. Press '),
                  WidgetSpan(alignment: PlaceholderAlignment.middle, child: Kbd('Ctrl')),
                  TextSpan(text: ' '),
                  WidgetSpan(alignment: PlaceholderAlignment.middle, child: Kbd('Alt')),
                  TextSpan(text: ' '),
                  WidgetSpan(alignment: PlaceholderAlignment.middle, child: Kbd('Space')),
                  TextSpan(text: ' to show the Dive Bar.'),
                ]),
                textAlign: TextAlign.center,
                style: TextStyle(fontSize: 12, height: 1.6, color: DiveColors.muted),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
