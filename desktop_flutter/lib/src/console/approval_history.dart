import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../models.dart';
import '../run_model.dart';
import '../theme.dart';
import '../ui/widgets.dart';
import 'console_format.dart';

/// One approval the runtime asked for, and what became of it.
class ApprovalRecord {
  const ApprovalRecord({
    required this.runId,
    required this.runText,
    required this.requestId,
    required this.action,
    required this.state,
    this.reason,
    this.requestedAt,
    this.waitedMs,
  });

  final String runId;

  /// What the session was asked to do (the run's first request).
  final String runText;
  final String requestId;

  /// The action, e.g. `Pressed Enter`.
  final String action;

  /// `pending`, `allowed`, `denied` or `unanswered` (the session ended first).
  final String state;
  final String? reason;
  final DateTime? requestedAt;
  final int? waitedMs;
}

/// The approvals asked in [run], newest first.
///
/// Sessions recorded before `approval_resolved` was journaled only carry the
/// request: the decision is then read from the action's result.
List<ApprovalRecord> approvalsOf(RunDetail run, {DiveLocale locale = DiveLocale.en}) {
  final progress = buildRunProgress(
    [for (final event in run.events) RunEventRecord(event)],
    locale: locale,
  );
  final finished = (run.meta.finishedAt ?? '').isNotEmpty;
  final records = <ApprovalRecord>[];
  for (final step in progress.steps) {
    final approval = step.approval;
    if (approval == null) continue;
    var state = approval.state;
    var reason = approval.reason;
    final requestReason = _requestReason(step);
    if (state == 'pending') {
      final output = step.output;
      final error = (output?.error ?? '').toLowerCase();
      if (output?.ok == true) {
        state = 'allowed';
      } else if (error.contains('approval denied') || error.contains('approval timed out')) {
        state = 'denied';
      } else if (finished || output != null) {
        state = 'unanswered';
      }
    }
    if (reason == requestReason) reason = null;
    records.add(ApprovalRecord(
      runId: run.meta.runId,
      runText: run.meta.text,
      // A standing grant answers without a request: key it by its step.
      requestId: approval.requestId.isEmpty ? step.id : approval.requestId,
      action: step.title,
      state: state,
      reason: _firstNonEmpty(reason, requestReason),
      requestedAt: _requestTime(step) ?? DateTime.tryParse(run.meta.startedAt ?? ''),
      waitedMs: step.waitedMs,
    ));
  }
  return records.reversed.toList();
}

String? _requestReason(RunStep step) {
  for (final event in step.rawEvents) {
    if (event.type == 'approval_request') return event.reason;
  }
  return null;
}

DateTime? _requestTime(RunStep step) {
  for (final event in step.rawEvents) {
    if (event.type == 'approval_request' || event.type == 'approval_resolved') {
      return DateTime.tryParse(event.timestamp ?? '');
    }
  }
  return null;
}

/// The runtime's English decision reasons, in the user's language.
String _reasonLabel(String reason, Translator t) => switch (reason) {
      'always allowed' => t('settings.approval.historyAlways'),
      'always allowed from now on' => t('settings.approval.historyGranted'),
      _ => localizeSidecarMessage(reason, t.locale),
    };

String? _firstNonEmpty(String? a, String? b) {
  if (a != null && a.trim().isNotEmpty) return a.trim();
  if (b != null && b.trim().isNotEmpty) return b.trim();
  return null;
}

/// The approvals asked and given in the last saved sessions, for the
/// "Approval & safety" settings.
class ApprovalHistory extends StatefulWidget {
  const ApprovalHistory({
    super.key,
    required this.listRuns,
    required this.getRun,
    required this.available,
    this.refreshKey,
    this.onOpenRun,
    this.runLimit = 40,
    this.maxRecords = 100,
  });

  final Future<List<RunMeta>> Function() listRuns;
  final Future<RunDetail> Function(String runId) getRun;

  /// False while the runtime is offline: nothing can be read.
  final bool available;

  /// Reloads when it changes (for example when a session starts or ends).
  final Object? refreshKey;

  /// Opens a session in History.
  final ValueChanged<String>? onOpenRun;
  final int runLimit;
  final int maxRecords;

  @override
  State<ApprovalHistory> createState() => _ApprovalHistoryState();
}

class _ApprovalHistoryState extends State<ApprovalHistory> {
  List<ApprovalRecord>? _records;
  String? _error;
  bool _loading = false;
  int _request = 0;
  String _filter = 'all';
  DiveLocale? _locale;

  /// The first load waits for the locale, which initState cannot read.
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final locale = context.t.locale;
    final first = _locale == null;
    final changed = _locale != locale;
    _locale = locale;
    if (widget.available && (first || changed)) unawaited(_load());
  }

  @override
  void didUpdateWidget(ApprovalHistory oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.available && (!oldWidget.available || oldWidget.refreshKey != widget.refreshKey)) {
      unawaited(_load());
    }
  }

  @override
  void dispose() {
    _request++;
    super.dispose();
  }

  Future<void> _load() async {
    final request = ++_request;
    final locale = _locale ?? DiveLocale.en;
    setState(() => _loading = true);
    try {
      final runs = await widget.listRuns();
      final records = <ApprovalRecord>[];
      for (final meta in runs.take(widget.runLimit)) {
        if (!mounted || request != _request) return;
        try {
          records.addAll(approvalsOf(await widget.getRun(meta.runId), locale: locale));
        } on Object {
          // A session whose journal cannot be read is skipped.
        }
        if (records.length >= widget.maxRecords) break;
      }
      records.sort((a, b) {
        final at = a.requestedAt, bt = b.requestedAt;
        if (at == null || bt == null) return 0;
        return bt.compareTo(at);
      });
      if (!mounted || request != _request) return;
      setState(() {
        _records = records.take(widget.maxRecords).toList();
        _error = null;
        _loading = false;
      });
    } on Object catch (err) {
      if (!mounted || request != _request) return;
      setState(() {
        _error = '$err';
        _loading = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final records = _records ?? const <ApprovalRecord>[];
    final shown = [
      for (final r in records)
        if (_filter == 'all' || r.state == _filter || (_filter == 'denied' && r.state == 'unanswered')) r,
    ];
    int count(String state) => records.where((r) => r.state == state).length;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          spacing: 8,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            for (final (key, label) in [
              ('all', '${t('settings.approval.historyAll')} ${records.length}'),
              ('pending', '${t('status.run.pending')} ${count('pending')}'),
              ('allowed', '${t('status.run.allowed')} ${count('allowed')}'),
              ('denied', '${t('status.run.denied')} ${count('denied') + count('unanswered')}'),
            ])
              SmallButton(
                key: ValueKey('approval-filter-$key'),
                label: label,
                active: _filter == key,
                onPressed: () => setState(() => _filter = key),
              ),
            SmallButton(
              key: const ValueKey('approval-history-refresh'),
              label: _loading ? t('settings.approval.historyLoading') : t('settings.approval.historyRefresh'),
              onPressed: !widget.available || _loading ? null : () => unawaited(_load()),
            ),
          ],
        ),
        const SizedBox(height: 10),
        if (_error case final error?)
          ErrorBanner(localizeErrorMessage(error, t.locale))
        else if (!widget.available && _records == null)
          _note(t('settings.approval.historyOffline'))
        else if (_records == null)
          _note(t('settings.approval.historyLoading'))
        else if (shown.isEmpty)
          _note(t('settings.approval.historyEmpty'))
        else
          for (final record in shown) _ApprovalRow(record, onOpen: widget.onOpenRun),
      ],
    );
  }

  Widget _note(String text) => Text(text, style: const TextStyle(fontSize: 12, color: DiveColors.muted));
}

class _ApprovalRow extends StatelessWidget {
  const _ApprovalRow(this.record, {this.onOpen});

  final ApprovalRecord record;
  final ValueChanged<String>? onOpen;

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final (color, label) = switch (record.state) {
      'allowed' => (DiveColors.green, t('status.run.allowed')),
      'denied' => (DiveColors.red, t('status.run.denied')),
      'unanswered' => (DiveColors.dim, t('settings.approval.historyUnanswered')),
      _ => (DiveColors.amber, t('status.run.pending')),
    };
    final when = record.requestedAt;
    final details = [
      if (when != null) formatStarted(when.toLocal(), t.locale),
      if (record.runText.trim().isNotEmpty) '“${record.runText.trim()}”',
      if (record.waitedMs case final waited? when record.state != 'pending') formatDurationMs(waited),
    ].join(' · ');
    final open = onOpen;
    return Padding(
      key: ValueKey('approval-${record.runId}-${record.requestId}'),
      padding: const EdgeInsets.only(bottom: 6),
      child: InkWell(
        borderRadius: BorderRadius.circular(9),
        onTap: open == null ? null : () => open(record.runId),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
          decoration: BoxDecoration(
            color: const Color(0x7308101E),
            border: Border.all(color: const Color(0xB3223352)),
            borderRadius: BorderRadius.circular(9),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Container(
                width: 92,
                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                decoration: BoxDecoration(
                  color: color.withValues(alpha: 0.14),
                  border: Border.all(color: color.withValues(alpha: 0.5)),
                  borderRadius: BorderRadius.circular(6),
                ),
                child: Text(
                  label,
                  textAlign: TextAlign.center,
                  style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: color),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      record.action,
                      style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: DiveColors.text),
                    ),
                    if (record.reason case final reason?)
                      Text(_reasonLabel(reason, t), style: const TextStyle(fontSize: 11.5, color: DiveColors.body)),
                    if (details.isNotEmpty)
                      Text(
                        details,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(fontSize: 11, color: DiveColors.muted),
                      ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// The standing "always allow" grants, each with Revoke.
class GrantList extends StatefulWidget {
  const GrantList({
    super.key,
    required this.listGrants,
    required this.revokeGrants,
    required this.available,
    this.refreshKey,
  });

  final Future<List<ApprovalGrant>> Function() listGrants;

  /// Revokes one grant, or all of them when id is null.
  final Future<void> Function({String? id}) revokeGrants;
  final bool available;
  final Object? refreshKey;

  @override
  State<GrantList> createState() => _GrantListState();
}

class _GrantListState extends State<GrantList> {
  List<ApprovalGrant>? _grants;
  String? _error;
  final Set<String> _revoking = {};
  int _request = 0;
  bool _started = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!_started && widget.available) {
      _started = true;
      unawaited(_load());
    }
  }

  @override
  void didUpdateWidget(GrantList oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.available && (!oldWidget.available || oldWidget.refreshKey != widget.refreshKey)) {
      _started = true;
      unawaited(_load());
    }
  }

  @override
  void dispose() {
    _request++;
    super.dispose();
  }

  Future<void> _load() async {
    final request = ++_request;
    try {
      final grants = await widget.listGrants();
      if (!mounted || request != _request) return;
      setState(() {
        _grants = grants;
        _error = null;
      });
    } on Object catch (err) {
      if (!mounted || request != _request) return;
      setState(() => _error = '$err');
    }
  }

  Future<void> _revoke(String? id) async {
    setState(() => _revoking.add(id ?? '*'));
    try {
      await widget.revokeGrants(id: id);
      if (!mounted) return;
      setState(() => _error = null);
    } on Object catch (err) {
      if (!mounted) return;
      setState(() => _error = '$err');
    } finally {
      if (mounted) setState(() => _revoking.remove(id ?? '*'));
    }
    await _load();
  }

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final grants = _grants;
    String when(String? iso) {
      final date = DateTime.tryParse(iso ?? '');
      return date == null ? '—' : formatStarted(date.toLocal(), t.locale);
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (_error case final error?) ...[ErrorBanner(localizeErrorMessage(error, t.locale)), const SizedBox(height: 8)],
        if (grants == null)
          Text(
            widget.available ? t('settings.approval.historyLoading') : t('settings.approval.historyOffline'),
            style: const TextStyle(fontSize: 12, color: DiveColors.muted),
          )
        else if (grants.isEmpty)
          Text(t('settings.approval.grantsEmpty'), style: const TextStyle(fontSize: 12, color: DiveColors.muted))
        else ...[
          for (final grant in grants)
            Padding(
              key: ValueKey('grant-${grant.id}'),
              padding: const EdgeInsets.only(bottom: 6),
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                decoration: BoxDecoration(
                  color: const Color(0x7308101E),
                  border: Border.all(color: const Color(0xB3223352)),
                  borderRadius: BorderRadius.circular(9),
                ),
                child: Row(
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            _capitalized(describeGrant(grant.tool, grant.app, t.locale, title: grant.title)),
                            style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: DiveColors.text),
                          ),
                          Text(
                            [
                              t('settings.approval.grantsCreated', {'when': when(grant.createdAt)}),
                              if (grant.uses > 0)
                                t('settings.approval.grantsUsed', {'count': grant.uses, 'when': when(grant.lastUsedAt)}),
                            ].join(' · '),
                            style: const TextStyle(fontSize: 11, color: DiveColors.muted),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(width: 8),
                    SmallButton(
                      key: ValueKey('revoke-${grant.id}'),
                      label: t('settings.approval.grantsRevoke'),
                      danger: true,
                      onPressed: _revoking.isEmpty ? () => unawaited(_revoke(grant.id)) : null,
                    ),
                  ],
                ),
              ),
            ),
          if (grants.length > 1)
            Align(
              alignment: Alignment.centerLeft,
              child: SmallButton(
                key: const ValueKey('revoke-all-grants'),
                label: t('settings.approval.grantsRevokeAll'),
                danger: true,
                onPressed: _revoking.isEmpty ? () => unawaited(_revoke(null)) : null,
              ),
            ),
        ],
      ],
    );
  }
}

String _capitalized(String text) => text.isEmpty ? text : text[0].toUpperCase() + text.substring(1);
