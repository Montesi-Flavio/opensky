import 'package:material_ui/material_ui.dart';

import '../models.dart';
import '../settings_meta.dart';
import '../theme.dart';
import '../ui/widgets.dart';
import 'console_format.dart';
import 'console_widgets.dart';

// Port of desktop/src/renderer/ConsoleSidebar.tsx.

sealed class TaskSelection {
  const TaskSelection();
}

class LiveSelection extends TaskSelection {
  const LiveSelection();

  @override
  bool operator ==(Object other) => other is LiveSelection;

  @override
  int get hashCode => 0;
}

class HistorySelection extends TaskSelection {
  const HistorySelection(this.runId);

  final String runId;

  @override
  bool operator ==(Object other) => other is HistorySelection && other.runId == runId;

  @override
  int get hashCode => runId.hashCode;
}

class SidebarLiveTask {
  const SidebarLiveTask({
    required this.prompt,
    required this.statusLabel,
    required this.statusClass,
    required this.duration,
    required this.running,
  });

  final String prompt;
  final String statusLabel;
  final String statusClass;
  final String duration;
  final bool running;
}

class ConsoleSidebar extends StatelessWidget {
  const ConsoleSidebar({
    super.key,
    required this.settingsOpen,
    required this.activeSettingsGroup,
    required this.dirtyGroups,
    required this.onSelectGroup,
    required this.onBackToTasks,
    required this.onOpenSettings,
    required this.sidecarAlive,
    required this.sidecarMessage,
    required this.voiceState,
    required this.config,
    required this.liveTask,
    required this.selection,
    required this.onSelectLive,
    required this.onSelectRun,
    required this.runs,
    required this.savedRunsCount,
    required this.runsLoading,
    required this.runsError,
    required this.onRetryRuns,
    required this.search,
    required this.searchFocus,
    required this.confirmClear,
    required this.clearing,
    required this.onRequestClear,
    required this.onCancelClear,
    required this.onConfirmClear,
    this.now,
  });

  final bool settingsOpen;
  final SettingsGroup activeSettingsGroup;
  final List<SettingsGroup> dirtyGroups;
  final ValueChanged<SettingsGroup> onSelectGroup;
  final VoidCallback onBackToTasks;
  final VoidCallback onOpenSettings;
  final bool sidecarAlive;
  final String sidecarMessage;
  final VoiceState voiceState;
  final ConfigView? config;
  final SidebarLiveTask? liveTask;
  final TaskSelection? selection;
  final VoidCallback onSelectLive;
  final ValueChanged<String> onSelectRun;
  final List<RunMeta> runs;
  final int savedRunsCount;
  final bool runsLoading;
  final String? runsError;
  final VoidCallback onRetryRuns;
  final TextEditingController search;
  final FocusNode searchFocus;
  final bool confirmClear;
  final bool clearing;
  final VoidCallback onRequestClear;
  final VoidCallback onCancelClear;
  final VoidCallback onConfirmClear;

  /// For tests; defaults to the current time.
  final DateTime? now;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.fromLTRB(12, 16, 12, 12),
      decoration: const BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [Color(0xFA0A1221), Color(0xFA080E1A)],
        ),
        border: Border(right: BorderSide(color: DiveColors.panelBorder)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          _brand(),
          const SizedBox(height: 12),
          if (!settingsOpen) ...[
            _searchBox(),
            const SizedBox(height: 12),
            Expanded(child: _taskList()),
            _clearZone(),
          ] else
            Expanded(child: _settingsNav()),
          const SizedBox(height: 12),
          _footer(),
        ],
      ),
    );
  }

  Widget _brand() => Padding(
        padding: const EdgeInsets.fromLTRB(6, 2, 6, 4),
        child: Row(
          children: [
            Container(
              width: 34,
              height: 34,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                gradient: const LinearGradient(
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                  colors: [DiveColors.accent, Color(0xFFA7F3D0)],
                ),
                borderRadius: BorderRadius.circular(10),
              ),
              child: const Text(
                '↗',
                style: TextStyle(color: Color(0xFF052E2B), fontSize: 18, fontWeight: FontWeight.w700),
              ),
            ),
            const SizedBox(width: 10),
            const Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    'iCode Dive',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 14, fontWeight: FontWeight.w700, color: DiveColors.text),
                  ),
                  Text(
                    'computer-use runtime',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 11, color: DiveColors.muted),
                  ),
                ],
              ),
            ),
          ],
        ),
      );

  Widget _searchBox() {
    return ListenableBuilder(
      listenable: Listenable.merge([search, searchFocus]),
      builder: (context, _) {
        final focused = searchFocus.hasFocus;
        return SizedBox(
          height: 32,
          child: Stack(
            alignment: Alignment.centerLeft,
            children: [
              TextField(
                controller: search,
                focusNode: searchFocus,
                style: const TextStyle(color: DiveColors.text, fontSize: 12),
                cursorColor: DiveColors.accent,
                decoration: InputDecoration(
                  isDense: true,
                  hintText: 'Search tasks…',
                  hintStyle: const TextStyle(color: DiveColors.dim, fontSize: 12),
                  filled: true,
                  fillColor: DiveColors.inputBg,
                  contentPadding: const EdgeInsets.symmetric(horizontal: 28, vertical: 9),
                  enabledBorder: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(9),
                    borderSide: const BorderSide(color: DiveColors.inputBorder),
                  ),
                  focusedBorder: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(9),
                    borderSide: const BorderSide(color: DiveColors.accentStrong),
                  ),
                ),
              ),
              const Positioned(
                left: 9,
                child: IgnorePointer(
                  child: Text('⌕', style: TextStyle(color: DiveColors.muted, fontSize: 14)),
                ),
              ),
              Positioned(
                right: 5,
                child: search.text.isNotEmpty
                    ? HoverBox(
                        onTap: search.clear,
                        builder: (hovered) => SizedBox(
                          width: 22,
                          height: 22,
                          child: Center(
                            child: Text(
                              '×',
                              style: TextStyle(
                                fontSize: 15,
                                height: 1,
                                color: hovered ? DiveColors.text : DiveColors.muted,
                              ),
                            ),
                          ),
                        ),
                      )
                    : IgnorePointer(
                        child: Opacity(
                          opacity: focused ? 0 : 1,
                          child: Container(
                            margin: const EdgeInsets.only(right: 2),
                            padding: const EdgeInsets.symmetric(horizontal: 4),
                            decoration: BoxDecoration(
                              border: Border.all(color: const Color(0x4D8EA2C0)),
                              borderRadius: BorderRadius.circular(4),
                            ),
                            child: Text('/', style: mono(size: 9, color: DiveColors.muted)),
                          ),
                        ),
                      ),
              ),
            ],
          ),
        );
      },
    );
  }

  Widget _taskList() {
    if (runsLoading && runs.isEmpty && liveTask == null) {
      return const _SidebarEmpty('Loading tasks…');
    }
    if (runsError != null) {
      return ListView(
        children: [
          Container(
            padding: const EdgeInsets.all(10),
            decoration: BoxDecoration(
              color: const Color(0x337F1D1D),
              border: Border.all(color: const Color(0x59F87171)),
              borderRadius: BorderRadius.circular(10),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(runsError!, style: const TextStyle(fontSize: 11, height: 1.4, color: Color(0xFFFECACA))),
                const SizedBox(height: 8),
                SmallButton(label: 'Retry', onPressed: onRetryRuns),
              ],
            ),
          ),
        ],
      );
    }
    final now = this.now ?? DateTime.now();
    final query = search.text.trim().toLowerCase();
    final filtered = query.isEmpty
        ? runs
        : runs
            .where((run) => (run.text.isEmpty ? '(empty task)' : run.text).toLowerCase().contains(query))
            .toList();
    final buckets = {for (final bucket in DayBucket.values) bucket: <RunMeta>[]};
    for (final run in filtered) {
      final date = DateTime.tryParse(run.startedAt ?? '');
      buckets[date == null ? DayBucket.earlier : dayBucket(date, now)]!.add(run);
    }
    const labels = {
      DayBucket.today: 'Today',
      DayBucket.yesterday: 'Yesterday',
      DayBucket.earlier: 'Earlier',
    };
    final children = <Widget>[
      if (liveTask != null) ...[
        const _GroupHeader('Current'),
        const SizedBox(height: 6),
        _liveRow(liveTask!),
      ],
      for (final bucket in DayBucket.values)
        if (buckets[bucket]!.isNotEmpty) ...[
          if (liveTask != null || bucket != DayBucket.values.first) const SizedBox(height: 12),
          _GroupHeader(labels[bucket]!, count: buckets[bucket]!.length),
          for (final run in buckets[bucket]!) ...[
            const SizedBox(height: 6),
            _runRow(run, bucket),
          ],
        ],
      if (filtered.isEmpty)
        _SidebarEmpty(
          query.isNotEmpty
              ? 'No tasks match “${search.text.trim()}”.'
              : 'No saved tasks yet. Start one from the Dive Bar.',
        ),
    ];
    return ListView(padding: const EdgeInsets.only(right: 2), children: children);
  }

  Widget _row({
    required bool selected,
    required VoidCallback onTap,
    required Widget top,
    required Widget meta,
  }) {
    return HoverBox(
      onTap: onTap,
      builder: (hovered) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 8),
        decoration: BoxDecoration(
          color: selected
              ? const Color(0x8C0F2E37)
              : (hovered ? const Color(0xBF101C31) : const Color(0x8C0D1627)),
          border: Border.all(
            color: selected
                ? DiveColors.accentStrong
                : (hovered ? const Color(0xFF2F4A73) : const Color(0x8C223352)),
          ),
          borderRadius: BorderRadius.circular(10),
        ),
        foregroundDecoration: selected
            ? const BoxDecoration(
                border: Border(left: BorderSide(color: DiveColors.accent, width: 2)),
              )
            : null,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [top, const SizedBox(height: 5), meta],
        ),
      ),
    );
  }

  static Widget _title(String text) => Expanded(
        child: Text(
          text,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: DiveColors.text),
        ),
      );

  static Widget _state(String label, String cls) => Text(
        label.toUpperCase(),
        style: TextStyle(
          fontSize: 9,
          fontWeight: FontWeight.w700,
          letterSpacing: 0.45,
          color: cls == 'idle' ? DiveColors.muted : statusColor(cls),
        ),
      );

  Widget _liveRow(SidebarLiveTask live) {
    return _row(
      selected: selection is LiveSelection,
      onTap: onSelectLive,
      top: Row(
        children: [
          StatusDot(live.statusClass, glow: live.running),
          const SizedBox(width: 7),
          _title(live.prompt.isEmpty ? '(empty task)' : live.prompt),
          const SizedBox(width: 7),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
            decoration: BoxDecoration(
              color: live.running ? DiveColors.accent : const Color(0x295EEAD4),
              borderRadius: BorderRadius.circular(999),
            ),
            child: Text(
              live.running ? 'LIVE' : 'CURRENT',
              style: TextStyle(
                fontSize: 8,
                fontWeight: FontWeight.w800,
                letterSpacing: 0.64,
                color: live.running ? const Color(0xFF052E2B) : DiveColors.accent,
              ),
            ),
          ),
        ],
      ),
      meta: Padding(
        padding: const EdgeInsets.only(left: 14),
        child: Row(
          children: [
            _state(live.statusLabel, live.statusClass),
            const SizedBox(width: 7),
            Text(live.duration, style: mono(size: 10, color: DiveColors.muted)),
          ],
        ),
      ),
    );
  }

  Widget _runRow(RunMeta run, DayBucket bucket) {
    final status = historyStatus(run);
    return _row(
      selected: selection == HistorySelection(run.runId),
      onTap: () => onSelectRun(run.runId),
      top: Row(
        children: [
          StatusDot(status.cls),
          const SizedBox(width: 7),
          _title(run.text.isEmpty ? '(empty task)' : run.text),
          const SizedBox(width: 7),
          Text(runTimeLabel(run, bucket), style: mono(size: 10, color: DiveColors.dim)),
        ],
      ),
      meta: Padding(
        padding: const EdgeInsets.only(left: 14),
        child: Row(
          children: [
            _state(status.label, status.cls),
            const SizedBox(width: 7),
            Text(historyDuration(run), style: mono(size: 10, color: DiveColors.muted)),
            const Spacer(),
            if ((run.model ?? '').isNotEmpty)
              ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 92),
                child: Text(
                  run.model!,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 10, color: Color(0xFF5C7192)),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _clearZone() {
    final Widget child;
    if (confirmClear) {
      child = Container(
        padding: const EdgeInsets.all(9),
        decoration: BoxDecoration(
          color: const Color(0x2E7F1D1D),
          border: Border.all(color: const Color(0x59F87171)),
          borderRadius: BorderRadius.circular(10),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              'Clear $savedRunsCount saved run${savedRunsCount == 1 ? '' : 's'}? This cannot be undone.',
              style: const TextStyle(fontSize: 11, height: 1.4, color: Color(0xFFFECACA)),
            ),
            const SizedBox(height: 8),
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                ConsoleButton(
                  label: clearing ? 'Clearing…' : 'Clear history',
                  kind: ConsoleButtonKind.danger,
                  height: 26,
                  onPressed: clearing ? null : onConfirmClear,
                ),
                SmallButton(label: 'Cancel', onPressed: clearing ? null : onCancelClear),
              ],
            ),
          ],
        ),
      );
    } else if (savedRunsCount > 0) {
      child = HoverBox(
        onTap: onRequestClear,
        builder: (hovered) => Container(
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 5),
          decoration: BoxDecoration(
            color: hovered ? const Color(0x08FFFFFF) : Colors.transparent,
            borderRadius: BorderRadius.circular(7),
          ),
          child: Text(
            'Clear history',
            style: TextStyle(fontSize: 11, color: hovered ? const Color(0xFFCBD5E1) : const Color(0xFF7388A8)),
          ),
        ),
      );
    } else {
      return const SizedBox.shrink();
    }
    return Container(
      margin: const EdgeInsets.only(top: 8),
      padding: const EdgeInsets.only(top: 8),
      decoration: const BoxDecoration(border: Border(top: BorderSide(color: Color(0x73223352)))),
      child: child,
    );
  }

  Widget _settingsNav() {
    return ListView(
      children: [
        Align(
          alignment: Alignment.centerLeft,
          child: HoverBox(
            onTap: onBackToTasks,
            builder: (hovered) => Container(
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
              decoration: BoxDecoration(
                color: hovered ? const Color(0x08FFFFFF) : Colors.transparent,
                borderRadius: BorderRadius.circular(6),
              ),
              child: Text(
                '← Back to tasks',
                style: TextStyle(fontSize: 11, color: hovered ? DiveColors.text : DiveColors.muted),
              ),
            ),
          ),
        ),
        const SizedBox(height: 8),
        const Padding(
          padding: EdgeInsets.fromLTRB(6, 4, 6, 0),
          child: _GroupHeader('Settings', padding: EdgeInsets.zero),
        ),
        const SizedBox(height: 8),
        for (final group in SettingsGroup.values) ...[
          HoverBox(
            onTap: () => onSelectGroup(group),
            builder: (hovered) {
              final active = group == activeSettingsGroup;
              return Container(
                padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 8),
                decoration: BoxDecoration(
                  color: active
                      ? const Color(0x8C0F2E37)
                      : (hovered ? const Color(0xA60F1E35) : Colors.transparent),
                  border: Border.all(
                    color: active
                        ? DiveColors.accentStrong
                        : (hovered ? const Color(0x802C4166) : Colors.transparent),
                  ),
                  borderRadius: BorderRadius.circular(9),
                ),
                child: Row(
                  children: [
                    SizedBox(
                      width: 16,
                      child: Text(
                        group.icon,
                        textAlign: TextAlign.center,
                        style: const TextStyle(fontSize: 12, color: Color(0xFF7DD3FC)),
                      ),
                    ),
                    const SizedBox(width: 9),
                    Expanded(
                      child: Text(
                        group.label,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: 12,
                          color: active ? DiveColors.text : DiveColors.header,
                        ),
                      ),
                    ),
                    if (dirtyGroups.contains(group))
                      const Tooltip(message: 'Unsaved changes in this section', child: _DirtyDot()),
                  ],
                ),
              );
            },
          ),
          const SizedBox(height: 4),
        ],
      ],
    );
  }

  Widget _footer() {
    final model = (config?.model ?? '').isEmpty ? 'model' : config!.model;
    final policy = (config?.policy ?? '').isEmpty ? 'policy' : config!.policy!;
    return Container(
      padding: const EdgeInsets.only(top: 10),
      decoration: const BoxDecoration(border: Border(top: BorderSide(color: Color(0xB3223352)))),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 8),
        decoration: BoxDecoration(
          color: const Color(0x8C0D1627),
          border: Border.all(color: const Color(0x8C223352)),
          borderRadius: BorderRadius.circular(10),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Container(
                  width: 7,
                  height: 7,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: sidecarAlive ? DiveColors.green : DiveColors.red,
                    boxShadow: sidecarAlive
                        ? const [BoxShadow(color: Color(0xBF34D399), blurRadius: 8)]
                        : null,
                  ),
                ),
                const SizedBox(width: 7),
                Expanded(
                  child: Text(
                    sidecarAlive ? 'Runtime online' : 'Runtime offline',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600, color: DiveColors.body),
                  ),
                ),
                if (voiceState != VoiceState.idle)
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                    decoration: BoxDecoration(
                      border: Border.all(
                        color: voiceState == VoiceState.processing ? DiveColors.amber : DiveColors.red,
                      ),
                      borderRadius: BorderRadius.circular(999),
                    ),
                    child: Text(
                      voiceState == VoiceState.processing ? 'TRANSCRIBING' : 'LISTENING',
                      style: TextStyle(
                        fontSize: 9,
                        fontWeight: FontWeight.w600,
                        color: voiceState == VoiceState.processing
                            ? const Color(0xFFFDE68A)
                            : const Color(0xFFFECACA),
                      ),
                    ),
                  ),
              ],
            ),
            const SizedBox(height: 6),
            Tooltip(
              message: sidecarMessage,
              child: Text(
                sidecarAlive
                    ? '$model · $policy'
                    : (sidecarMessage.isEmpty ? 'sidecar unavailable' : sidecarMessage),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: mono(size: 10, color: const Color(0xFF7388A8)),
              ),
            ),
            if (!settingsOpen) ...[
              const SizedBox(height: 8),
              HoverBox(
                onTap: onOpenSettings,
                builder: (hovered) => Container(
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
                  decoration: BoxDecoration(
                    border: Border.all(
                      color: hovered ? DiveColors.accentStrong : const Color(0x99223352),
                    ),
                    borderRadius: BorderRadius.circular(8),
                  ),
                  child: Row(
                    children: [
                      Text(
                        '⚙',
                        style: TextStyle(
                          fontSize: 11.5,
                          color: hovered ? DiveColors.accent : const Color(0xFFCBD5E1),
                        ),
                      ),
                      const SizedBox(width: 7),
                      Expanded(
                        child: Text(
                          'Settings',
                          style: TextStyle(
                            fontSize: 11.5,
                            color: hovered ? DiveColors.accent : const Color(0xFFCBD5E1),
                          ),
                        ),
                      ),
                      if (dirtyGroups.isNotEmpty) const _DirtyDot(),
                    ],
                  ),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class _GroupHeader extends StatelessWidget {
  const _GroupHeader(this.label, {this.count, this.padding = const EdgeInsets.symmetric(horizontal: 6)});

  final String label;
  final int? count;
  final EdgeInsets padding;

  @override
  Widget build(BuildContext context) => Padding(
        padding: padding,
        child: Row(
          children: [
            Expanded(
              child: Text(
                label.toUpperCase(),
                style: const TextStyle(
                  fontSize: 9.5,
                  fontWeight: FontWeight.w700,
                  letterSpacing: 0.95,
                  color: Color(0xFF7388A8),
                ),
              ),
            ),
            if (count != null) Text('$count', style: mono(size: 9.5, color: const Color(0xFF5D7394))),
          ],
        ),
      );
}

class _SidebarEmpty extends StatelessWidget {
  const _SidebarEmpty(this.text);

  final String text;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 16),
        child: Text(
          text,
          textAlign: TextAlign.center,
          style: const TextStyle(fontSize: 11.5, height: 1.5, color: DiveColors.dim),
        ),
      );
}

class _DirtyDot extends StatelessWidget {
  const _DirtyDot();

  @override
  Widget build(BuildContext context) => Container(
        width: 6,
        height: 6,
        decoration: const BoxDecoration(
          shape: BoxShape.circle,
          color: DiveColors.amber,
          boxShadow: [BoxShadow(color: Color(0x99FBBF24), blurRadius: 6)],
        ),
      );
}
