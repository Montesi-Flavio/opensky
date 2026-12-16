import '../models.dart';

// Formatting helpers from desktop/src/renderer/App.tsx and ConsoleSidebar.tsx.

String formatDurationMs(int? ms) {
  if (ms == null || ms < 0) return '—';
  if (ms < 1000) return '${ms}ms';
  if (ms < 60000) return '${(ms / 1000).toStringAsFixed(1)}s';
  final totalSeconds = ms ~/ 1000;
  return '${totalSeconds ~/ 60}:${(totalSeconds % 60).toString().padLeft(2, '0')}';
}

String _two(int value) => value.toString().padLeft(2, '0');

const _months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/// "Mar 4, 14:05", like `toLocaleString([], {month: 'short', day, hour, minute})`.
String formatStarted(DateTime? date) {
  if (date == null) return '';
  final local = date.toLocal();
  return '${_months[local.month - 1]} ${local.day}, ${_two(local.hour)}:${_two(local.minute)}';
}

String formatClock(DateTime date, {bool seconds = true}) {
  final local = date.toLocal();
  final hm = '${_two(local.hour)}:${_two(local.minute)}';
  return seconds ? '$hm:${_two(local.second)}' : hm;
}

String formatEventTime(RunEvent event) {
  final date = DateTime.tryParse(event.timestamp ?? '');
  return date == null ? '—' : formatClock(date);
}

/// Status label and CSS-like class (`done`, `error`, `stopped`, `working`,
/// `reviewing`, `idle`).
typedef StatusInfo = ({String label, String cls});

StatusInfo historyStatus(RunMeta meta) => switch (meta.finishReason) {
      'done' => (label: 'done', cls: 'done'),
      'failed' => (label: 'failed', cls: 'error'),
      'stopped' => (label: 'stopped', cls: 'stopped'),
      null || '' => (label: 'incomplete', cls: 'error'),
      final reason => (label: reason, cls: 'error'),
    };

String historyDuration(RunMeta meta) {
  final duration = meta.duration;
  return duration == null ? '—' : formatDurationMs(duration.inMilliseconds);
}

({String header, String sidebar, String cls}) liveStatusInfo(SidecarState state) =>
    switch (state) {
      SidecarState.planning => (header: 'planning', sidebar: 'working', cls: 'working'),
      SidecarState.executing => (header: 'executing', sidebar: 'working', cls: 'working'),
      SidecarState.reviewing => (header: 'reviewing', sidebar: 'reviewing', cls: 'reviewing'),
      SidecarState.done => (header: 'done', sidebar: 'done', cls: 'done'),
      SidecarState.stopped => (header: 'stopped', sidebar: 'stopped', cls: 'stopped'),
      SidecarState.error => (header: 'error', sidebar: 'error', cls: 'error'),
      _ => (header: 'idle', sidebar: 'idle', cls: 'idle'),
    };

enum DayBucket { today, yesterday, earlier }

DayBucket dayBucket(DateTime date, DateTime now) {
  final local = date.toLocal();
  final todayStart = DateTime(now.year, now.month, now.day);
  final yesterdayStart = DateTime(now.year, now.month, now.day - 1);
  if (!local.isBefore(todayStart)) return DayBucket.today;
  if (!local.isBefore(yesterdayStart)) return DayBucket.yesterday;
  return DayBucket.earlier;
}

String runTimeLabel(RunMeta run, DayBucket bucket) {
  final date = DateTime.tryParse(run.startedAt ?? '')?.toLocal();
  if (date == null) return '—';
  final time = formatClock(date, seconds: false);
  return bucket == DayBucket.earlier ? '${date.month}/${date.day} $time' : time;
}
