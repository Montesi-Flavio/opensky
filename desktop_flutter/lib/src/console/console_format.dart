import '../i18n/i18n.dart';
import '../models.dart';

// Formatting helpers from desktop/src/renderer/App.tsx and ConsoleSidebar.tsx.

String formatDurationMs(int? ms) {
  if (ms == null || ms < 0) return '—';
  if (ms < 1000) return '${ms}ms';
  if (ms < 60000) return '${(ms / 1000).toStringAsFixed(1)}s';
  final totalSeconds = ms ~/ 1000;
  return '${totalSeconds ~/ 60}:${(totalSeconds % 60).toString().padLeft(2, '0')}';
}

/// "Mar 4, 02:05 PM", like `toLocaleString(locale, {month: 'short', day, hour, minute})`.
String formatStarted(DateTime? date, [DiveLocale locale = DiveLocale.en]) {
  if (date == null) return '';
  return formatDateTime(date, locale);
}

/// Upstream `formatTime` (with seconds) or `formatClock` (without).
String formatClock(DateTime date, {bool seconds = true, DiveLocale locale = DiveLocale.en}) =>
    formatTime(date, locale, seconds: seconds);

String formatEventTime(RunEvent event, [DiveLocale locale = DiveLocale.en]) {
  final date = DateTime.tryParse(event.timestamp ?? '');
  return date == null ? '—' : formatClock(date, locale: locale);
}

/// Status label and CSS-like class (`done`, `error`, `stopped`, `working`,
/// `reviewing`, `idle`).
typedef StatusInfo = ({String label, String cls});

StatusInfo historyStatus(RunMeta meta, [Translator t = Translator.english]) => switch (meta.finishReason) {
      'done' => (label: t('status.run.done'), cls: 'done'),
      'failed' => (label: t('status.run.failed'), cls: 'error'),
      'stopped' => (label: t('status.run.stopped'), cls: 'stopped'),
      null || '' => (label: t('status.run.incomplete'), cls: 'error'),
      final reason => (label: reason, cls: 'error'),
    };

String historyDuration(RunMeta meta) {
  final duration = meta.duration;
  return duration == null ? '—' : formatDurationMs(duration.inMilliseconds);
}

enum DayBucket { today, yesterday, earlier }

DayBucket dayBucket(DateTime date, DateTime now) {
  final local = date.toLocal();
  final todayStart = DateTime(now.year, now.month, now.day);
  final yesterdayStart = DateTime(now.year, now.month, now.day - 1);
  if (!local.isBefore(todayStart)) return DayBucket.today;
  if (!local.isBefore(yesterdayStart)) return DayBucket.yesterday;
  return DayBucket.earlier;
}

/// "08:34 PM" today and yesterday, "Mar 4 08:34 PM" earlier (in [locale]).
String runTimeLabel(RunMeta run, DayBucket bucket, [DiveLocale locale = DiveLocale.en]) {
  final date = DateTime.tryParse(run.startedAt ?? '')?.toLocal();
  if (date == null) return '—';
  final time = formatClock(date, seconds: false, locale: locale);
  if (bucket != DayBucket.earlier) return time;
  return '${formatMonthDay(date, locale)} $time';
}
