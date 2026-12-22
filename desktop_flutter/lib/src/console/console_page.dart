import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../app_controller.dart';
import '../desktop_actions.dart' as actions;
import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../models.dart';
import '../settings.dart';
import '../settings_meta.dart';
import '../shell/protocol.dart' show ConsoleSection;
import '../shell/shell_controller.dart' show ConsoleCommand, ConsoleNavigate;
import '../theme.dart';
import '../ui/widgets.dart';
import 'console_format.dart';
import 'console_sidebar.dart';
import 'console_widgets.dart';
import 'settings_view.dart';
import 'task_detail.dart';

// Port of desktop/src/renderer/App.tsx (UI-3 Console). Since upstream v0.3.0
// the Console only browses saved realtime sessions; the session itself runs
// from the Dive Bar.

class ConsolePage extends StatefulWidget {
  const ConsolePage({
    super.key,
    required this.app,
    required this.commands,
    required this.saveSettings,
    this.openDataFolder,
    this.openOnboarding,
    this.openExternal,
    this.exportLogs,
    this.continueConversation,
    this.platform = 'win32',
  });

  final AppController app;
  final Stream<ConsoleCommand> commands;
  final SaveSettings saveSettings;
  final Future<void> Function()? openDataFolder;
  final VoidCallback? openOnboarding;
  final Future<void> Function(String url)? openExternal;

  /// Bundles the local logs into a file the user picks (Settings → Privacy);
  /// returns the saved path, or null when canceled.
  final Future<String?> Function(String dialogTitle)? exportLogs;

  /// Starts a session that carries on a saved one (fork addition).
  final void Function(String runId)? continueConversation;

  /// Node-style platform name for Settings → Desktop & Bridge.
  final String platform;

  @override
  State<ConsolePage> createState() => ConsolePageState();
}

@visibleForTesting
class ConsolePageState extends State<ConsolePage> {
  bool _settingsOpen = false;
  HistorySelection? _selection;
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
  SettingsGroup _settingsGroup = SettingsGroup.model;
  List<SettingsGroup> _dirtyGroups = const [];
  bool _confirmClear = false;
  bool _clearing = false;
  String? _error;
  Timer? _runsRefresh;
  StreamSubscription<ConsoleCommand>? _commands;
  bool _wasAlive = false;
  bool _wasLive = false;

  AppController get _app => widget.app;

  HistorySelection? get selection => _selection;

  @override
  void initState() {
    super.initState();
    _app.addListener(_onApp);
    _search.addListener(() => setState(() {}));
    _commands = widget.commands.listen(_onCommand);
    _wasAlive = _app.sidecarAlive;
    _wasLive = _app.liveActive;
    unawaited(_refreshRuns());
  }

  @override
  void dispose() {
    _app.removeListener(_onApp);
    unawaited(_commands?.cancel());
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
    // Reload the session list when the runtime comes online (the list may have
    // been requested while it was still starting) and when a session ends.
    final live = _app.liveActive;
    final sessionEnded = _wasLive && !live;
    _wasLive = live;
    if (cameOnline || sessionEnded) {
      _runsRefresh?.cancel();
      _runsRefresh = Timer(const Duration(milliseconds: 300), () => unawaited(_refreshRuns()));
    }
    setState(() {});
  }

  Future<List<RunMeta>?> _refreshRuns() async {
    setState(() {
      _runsLoading = true;
      _runsError = null;
    });
    try {
      final runs = await _app.listRuns(limit: 100);
      if (!mounted) return null;
      setState(() => _runs = runs);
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
      case ConsoleNavigate(section: ConsoleSection.settings):
        _openSettings();
      case ConsoleNavigate():
        _search.clear();
        setState(() {
          _detailEpoch++;
          _settingsOpen = false;
          _dirtyGroups = const [];
          _error = null;
        });
        unawaited(_refreshRuns());
    }
  }

  void _openSettings() {
    // Fork addition: the Bar, with its stop button, is hidden behind the
    // Console, and settings cannot be saved during a session. Do not keep the
    // microphone open there.
    if (_app.liveActive) unawaited(_app.stopLive());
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

  /// Changes the selection and loads the session's detail.
  void _select(HistorySelection? next) {
    if (next == _selection) return;
    _selection = next;
    if (next != null) {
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

  /// Like App.tsx: select the newest session when nothing (or a session that
  /// no longer exists) is selected.
  void _reconcileSelection() {
    final selection = _selection;
    if (selection == null && _runs.isNotEmpty) {
      _select(HistorySelection(_runs.first.runId));
      return;
    }
    if (selection != null && !_runsLoading && !_runs.any((run) => run.runId == selection.runId)) {
      _select(_runs.isEmpty ? null : HistorySelection(_runs.first.runId));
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
        _select(null);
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
    });
    unawaited(_app.refreshConfig());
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
              config: app.config,
              selection: _selection,
              onSelectRun: (runId) => setState(() {
                _select(HistorySelection(runId));
                _error = null;
                _historyError = null;
              }),
              runs: _runs,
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
                    running: app.liveActive,
                    config: app.config,
                    platform: widget.platform,
                    onDirtyGroupsChange: (groups) => setState(() => _dirtyGroups = groups),
                    onSave: widget.saveSettings,
                    onSaved: _onSettingsSaved,
                    listLiveProviders: app.listLiveProviders,
                    listInputDevices: app.listInputDevices,
                    listRuns: app.listRuns,
                    getRun: app.getRun,
                    listGrants: app.listGrants,
                    revokeGrants: app.revokeGrants,
                    onOpenRun: (runId) {
                      _leaveSettings();
                      setState(() {
                        _select(HistorySelection(runId));
                        _error = null;
                        _historyError = null;
                      });
                    },
                    openDataFolder: widget.openDataFolder ?? () => actions.openDataFolder(app.dataDir),
                    openOnboarding: widget.openOnboarding,
                    openExternal: widget.openExternal,
                    exportLogs: widget.exportLogs,
                  )
                : Padding(
                    padding: const EdgeInsets.fromLTRB(20, 18, 20, 20),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        if (_error != null) ...[
                          ErrorBanner(localizeErrorMessage(_error, context.t.locale)),
                          const SizedBox(height: 12),
                        ],
                        Expanded(child: _taskView()),
                      ],
                    ),
                  ),
          ),
        ],
      ),
    );
  }

  Widget _taskView() {
    final t = context.t;
    final selection = _selection;
    if (selection == null) return const _TasksEmpty();
    if (_historyError != null) {
      return Center(child: ErrorBanner(localizeErrorMessage(_historyError, t.locale)));
    }
    final meta = _historyDetail?.meta;
    final status = meta == null ? (label: t('status.run.loading'), cls: 'idle') : historyStatus(meta, t);
    return TaskDetail(
      key: ValueKey('history:${selection.runId}:$_detailEpoch'),
      header: TaskDetailHeader(
        prompt: meta?.text ?? '',
        status: status.label,
        statusClass: status.cls,
        duration: meta == null ? '—' : historyDuration(meta),
        startedAt: meta == null ? null : formatStarted(DateTime.tryParse(meta.startedAt ?? ''), t.locale),
        runtime: meta == null ? null : '${meta.mode ?? '—'} / ${meta.model ?? '—'}',
        policy: meta?.policy,
        runId: meta?.runId,
        taskId: meta?.taskId,
      ),
      events: [
        for (final event in _historyDetail?.events ?? const <RunEvent>[])
          TaskDetailEvent(event, timeLabel: formatEventTime(event, context.t.locale)),
      ],
      dataDir: _app.dataDir,
      savedRunId: selection.runId,
      loading: _historyLoading || _historyDetail == null,
      emptyStepsText: t('task.emptySteps.history'),
      canReplay: true,
      onContinue: widget.continueConversation == null || !_app.sidecarAlive
          ? null
          : () => widget.continueConversation!(selection.runId),
    );
  }
}

class _TasksEmpty extends StatelessWidget {
  const _TasksEmpty();

  @override
  Widget build(BuildContext context) {
    final t = context.t;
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
            Text(
              t('tasks.empty.title'),
              style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w700, color: DiveColors.text),
            ),
            const SizedBox(height: 8),
            ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 420),
              child: Text.rich(
                TextSpan(children: [
                  TextSpan(text: t('tasks.empty.bodyPrefix')),
                  const WidgetSpan(alignment: PlaceholderAlignment.middle, child: Kbd('Ctrl')),
                  const TextSpan(text: ' '),
                  const WidgetSpan(alignment: PlaceholderAlignment.middle, child: Kbd('Shift')),
                  const TextSpan(text: ' '),
                  const WidgetSpan(alignment: PlaceholderAlignment.middle, child: Kbd('Space')),
                  TextSpan(text: t('tasks.empty.bodyMiddle')),
                  const WidgetSpan(alignment: PlaceholderAlignment.middle, child: Kbd('Ctrl')),
                  const TextSpan(text: ' '),
                  const WidgetSpan(alignment: PlaceholderAlignment.middle, child: Kbd('Alt')),
                  const TextSpan(text: ' '),
                  const WidgetSpan(alignment: PlaceholderAlignment.middle, child: Kbd('Space')),
                  TextSpan(text: t('tasks.empty.bodySuffix')),
                ]),
                textAlign: TextAlign.center,
                style: const TextStyle(fontSize: 12, height: 1.6, color: DiveColors.muted),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
