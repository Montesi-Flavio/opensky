import 'dart:async';
import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';
import 'package:record/record.dart' show InputDevice;

import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../models.dart';
import '../settings.dart';
import '../settings_meta.dart';
import '../theme.dart';
import '../ui/widgets.dart';
import 'approval_history.dart';
import 'console_widgets.dart';

// Port of desktop/src/renderer/SettingsView.tsx.

typedef SaveSettings = Future<void> Function(
  AppSettings next,
  SecretUpdate? secret,
  void Function(String stage, [String? message]) onProgress,
);

/// Link the About card may open (same allowlist as the Electron shell's
/// OPEN_EXTERNAL handler).
const repositoryUrl = 'https://github.com/icodehq/icode-dive';
const releaseLabel = 'v0.5.19';

String platformLabel(String platform) => switch (platform) {
      'win32' => 'Windows',
      'darwin' => 'macOS',
      'linux' => 'Linux',
      _ => platform,
    };

String _policyLabel(String? policy, Translator t) => switch (policy) {
      'review' => t('settings.policy.review'),
      'auto' => t('settings.policy.auto'),
      'dry-run' => t('settings.policy.dryRun'),
      _ => policy ?? '—',
    };

/// [error] localized, or null when there is none.
String? _localizedError(String? error, DiveLocale locale) =>
    error == null ? null : localizeErrorMessage(error, locale);

const _strong = TextStyle(color: Color(0xFFF0F5FF), fontWeight: FontWeight.w600);

class SettingsView extends StatefulWidget {
  const SettingsView({
    super.key,
    required this.snapshot,
    required this.activeGroup,
    required this.dataDir,
    required this.sidecarAlive,
    required this.running,
    required this.config,
    required this.onDirtyGroupsChange,
    required this.onSave,
    required this.onSaved,
    required this.listLiveProviders,
    required this.openDataFolder,
    this.openOnboarding,
    this.openExternal,
    this.exportLogs,
    this.listInputDevices,
    this.listRuns,
    this.getRun,
    this.listGrants,
    this.revokeGrants,
    this.onOpenRun,
    this.platform = 'win32',
  });

  final SettingsSnapshot snapshot;
  final SettingsGroup activeGroup;
  final String dataDir;
  final bool sidecarAlive;

  /// A voice session is active; saving waits until it ends.
  final bool running;
  final ConfigView? config;
  final ValueChanged<List<SettingsGroup>> onDirtyGroupsChange;
  final SaveSettings onSave;
  final VoidCallback onSaved;
  final Future<List<LiveProviderInfo>> Function() listLiveProviders;
  final Future<void> Function() openDataFolder;

  /// Standing "always allow" grants; null hides them.
  final Future<List<ApprovalGrant>> Function()? listGrants;
  final Future<void> Function({String? id})? revokeGrants;

  /// Saved sessions, read for the approval history; null hides it.
  final Future<List<RunMeta>> Function()? listRuns;
  final Future<RunDetail> Function(String runId)? getRun;

  /// Opens a saved session in History.
  final ValueChanged<String>? onOpenRun;

  /// Re-runs the setup guide.
  final VoidCallback? openOnboarding;
  final Future<void> Function(String url)? openExternal;

  /// Bundles the local logs into a file the user picks; returns the saved
  /// path, or null when canceled. Null disables Export logs.
  final Future<String?> Function(String dialogTitle)? exportLogs;

  /// Lists the microphones for the Microphone picker; [requestAccess] asks for
  /// permission first (the Refresh button). Null shows only System default.
  final Future<List<InputDevice>> Function({bool requestAccess})? listInputDevices;

  /// `process.platform`-style id for the Desktop group.
  final String platform;

  @override
  State<SettingsView> createState() => SettingsViewState();
}

/// What the user typed for one stored API key.
class _SecretInput {
  final controller = TextEditingController();
  bool show = false;

  /// Remove the stored key on save.
  bool clear = false;

  String get value => controller.text.trim();
  bool get dirty => value.isNotEmpty || clear;

  void reset() {
    controller.clear();
    show = false;
    clear = false;
  }
}

@visibleForTesting
class SettingsViewState extends State<SettingsView> {
  late AppSettings _form;
  final _secrets = {for (final kind in ApiKeyKind.values) kind: _SecretInput()};
  final _workspace = TextEditingController();

  /// The text fields of Agent mode, by setting.
  final _texts = {
    for (final field in const [
      'plannerBaseUrl', 'plannerModel', 'ttsVoice', //
      'deepseekBaseUrl', 'deepseekModel', 'deepseekTtsVoice',
      'qwenModel', 'qwenAsrModel', 'qwenTtsModel', 'qwenTtsVoice',
      'claudeBaseUrl', 'claudeModel',
    ])
      field: TextEditingController(),
  };
  bool _saving = false;
  String _stage = 'idle';
  String? _saveMessage;
  String? _error;
  String? _folderError;
  String? _logsMessage;
  String? _logsError;
  bool _exportingLogs = false;
  bool _advancedOpen = false;
  List<LiveProviderInfo> _providers = const [];
  String? _providersError;
  int _providersRequest = 0;
  List<SettingsGroup> _reportedDirty = const [];
  List<InputDevice> _audioInputs = const [];
  int _audioInputsRequest = 0;

  @override
  void initState() {
    super.initState();
    _workspace.addListener(_onWorkspace);
    _reset(widget.snapshot.settings);
    if (widget.sidecarAlive) unawaited(_loadProviders());
    unawaited(_loadAudioInputs());
  }

  Future<void> _loadAudioInputs({bool requestAccess = false}) async {
    final list = widget.listInputDevices;
    if (list == null) return;
    final request = ++_audioInputsRequest;
    List<InputDevice> inputs;
    try {
      inputs = await list(requestAccess: requestAccess);
    } on Object {
      inputs = const [];
    }
    if (!mounted || request != _audioInputsRequest) return;
    setState(() => _audioInputs = inputs);
  }

  @override
  void didUpdateWidget(SettingsView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.snapshot, widget.snapshot)) _reset(widget.snapshot.settings);
    if (widget.sidecarAlive &&
        (!oldWidget.sidecarAlive ||
            oldWidget.snapshot.settings.liveProvider != widget.snapshot.settings.liveProvider)) {
      unawaited(_loadProviders());
    }
  }

  @override
  void dispose() {
    _providersRequest++;
    _audioInputsRequest++;
    for (final controller in [
      for (final secret in _secrets.values) secret.controller,
      _workspace,
      ..._texts.values,
    ]) {
      controller.dispose();
    }
    super.dispose();
  }

  Future<void> _loadProviders() async {
    final request = ++_providersRequest;
    try {
      final providers = await widget.listLiveProviders();
      if (!mounted || request != _providersRequest) return;
      setState(() {
        _providers = providers;
        _providersError = null;
        if (!_form.agentMode) _form = _withDefaultProvider(_form);
      });
    } on Object catch (err) {
      if (!mounted || request != _providersRequest) return;
      setState(() => _providersError = '$err');
    }
  }

  void _reset(AppSettings settings) {
    _form = settings;
    _resetSecrets();
    _setText(_workspace, _onWorkspace, settings.liveWorkspaceId);
    final values = settings.toJson();
    _texts.forEach((field, controller) => controller.text = '${values[field]}');
  }

  void _resetSecrets() {
    for (final secret in _secrets.values) {
      secret.reset();
    }
  }

  static void _setText(TextEditingController controller, VoidCallback listener, String text) {
    controller.removeListener(listener);
    controller.value = TextEditingValue(
      text: text,
      selection: TextSelection.collapsed(offset: text.length),
    );
    controller.addListener(listener);
  }

  bool get _secretDirty => _secrets.values.any((secret) => secret.dirty);

  /// The key is typed in, or stored and not about to be removed.
  bool _hasKey(ApiKeyKind kind) {
    final secret = _secrets[kind]!;
    return secret.value.isNotEmpty || (widget.snapshot.configuredKeys.contains(kind) && !secret.clear);
  }

  void _onWorkspace() {
    final normalized = normalizeWorkspaceIdInput(_workspace.text);
    if (normalized != _workspace.text) _setText(_workspace, _onWorkspace, normalized);
    if (normalized != _form.liveWorkspaceId) {
      _update(_form.copyWith(liveWorkspaceId: normalized));
    } else {
      setState(() {});
    }
  }

  void _update(AppSettings next) => setState(() {
        _form = next;
        _touched();
      });

  void _touched() {
    _stage = 'idle';
    _saveMessage = null;
    _error = null;
    _folderError = null;
  }

  /// Realtime mode needs a provider: without one, the first real one (mock is
  /// for tests).
  AppSettings _withDefaultProvider(AppSettings settings) {
    if (settings.liveProvider.isNotEmpty || _providers.isEmpty) return settings;
    final provider = _providers.firstWhere((item) => item.id != 'mock', orElse: () => _providers.first);
    return settings.copyWith(liveProvider: provider.id, liveModel: provider.defaultModel);
  }

  void _selectVoiceMode(String mode) {
    final next = _form.copyWith(voiceMode: mode);
    _update(next.agentMode ? next : _withDefaultProvider(next));
  }

  void _selectProvider(String providerId) {
    LiveProviderInfo? provider;
    for (final item in _providers) {
      if (item.id == providerId) provider = item;
    }
    _update(_form.copyWith(liveProvider: providerId, liveModel: provider?.defaultModel ?? ''));
  }

  List<SettingsGroup> get _dirty {
    final groups = computeDirtyGroups(widget.snapshot.settings, _form);
    if (_secretDirty && !groups.contains(SettingsGroup.model)) {
      groups.add(SettingsGroup.model);
    }
    return groups;
  }

  Object? _value(String field) => _form.toJson()[field];

  void _discard() => setState(() {
        _reset(widget.snapshot.settings);
        _error = null;
        _stage = 'idle';
        _saveMessage = null;
        _folderError = null;
      });

  Future<void> _save() async {
    if (_saving || widget.running || _dirty.isEmpty) return;
    setState(() {
      _saving = true;
      _stage = 'saving';
      _saveMessage = null;
      _error = null;
    });
    try {
      final secret = SecretUpdate(
        keys: {
          for (final MapEntry(key: kind, value: secret) in _secrets.entries)
            if (secret.value.isNotEmpty) kind: secret.value,
        },
        clear: {
          for (final MapEntry(key: kind, value: secret) in _secrets.entries)
            if (secret.clear) kind,
        },
      ).orNull;
      await widget.onSave(_form, secret, (stage, [message]) {
        if (!mounted || !_saving) return;
        setState(() {
          _stage = stage;
          if (stage == 'error') {
            _saveMessage = message;
            // An empty error shows the generic "Failed to save settings".
            _error = message ?? '';
          }
        });
      });
      if (!mounted) return;
      setState(() {
        _resetSecrets();
        _stage = 'ready';
      });
      widget.onSaved();
    } on Object catch (err) {
      if (mounted) {
        setState(() {
          _stage = 'error';
          _error = '$err';
        });
      }
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _openFolder() async {
    setState(() => _folderError = null);
    try {
      await widget.openDataFolder();
    } on Object catch (err) {
      if (mounted) setState(() => _folderError = '$err');
    }
  }

  Future<void> _exportLogs() async {
    final export = widget.exportLogs;
    if (export == null || _exportingLogs) return;
    setState(() {
      _logsError = null;
      _logsMessage = null;
      _exportingLogs = true;
    });
    try {
      final path = await export(context.t('settings.privacy.exportLogsTitle'));
      if (mounted && path != null) {
        setState(() => _logsMessage = context.t('settings.privacy.exportLogsSaved', {'path': path}));
      }
    } on Object catch (err) {
      if (mounted) setState(() => _logsError = '$err');
    } finally {
      if (mounted) setState(() => _exportingLogs = false);
    }
  }

  VoidCallback? _external(String? url) {
    final open = widget.openExternal;
    if (open == null || url == null || url.isEmpty) return null;
    return () => unawaited(open(url).catchError((Object _) {}));
  }

  @override
  Widget build(BuildContext context) {
    final dirty = _dirty;
    if (dirty.length != _reportedDirty.length || !dirty.every(_reportedDirty.contains)) {
      _reportedDirty = dirty;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) widget.onDirtyGroupsChange(dirty);
      });
    }
    final t = context.t;
    final group = widget.activeGroup;
    final error = _localizedError(_error, t.locale);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Expanded(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(24, 20, 24, 24),
            children: [
              Text(
                t(group.labelKey),
                style: const TextStyle(
                  fontSize: 20,
                  fontWeight: FontWeight.w700,
                  letterSpacing: -0.2,
                  color: Color(0xFFF0F5FF),
                ),
              ),
              const SizedBox(height: 4),
              Text(
                t(group.descriptionKey),
                style: const TextStyle(fontSize: 12, height: 1.45, color: DiveColors.muted),
              ),
              const SizedBox(height: 14),
              if (error != null) ...[
                ErrorBanner(error.isEmpty ? t('settings.save.failed') : error),
                const SizedBox(height: 14),
              ],
              Align(
                alignment: Alignment.topLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 780),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: _gap(_cards(group, t), 14),
                  ),
                ),
              ),
            ],
          ),
        ),
        _saveBar(dirty.isNotEmpty, t),
      ],
    );
  }

  static List<Widget> _gap(List<Widget> children, double gap) => [
        for (var i = 0; i < children.length; i++) ...[
          if (i > 0) SizedBox(height: gap),
          children[i],
        ],
      ];

  List<Widget> _cards(SettingsGroup group, Translator t) {
    final snapshot = widget.snapshot;
    switch (group) {
      case SettingsGroup.model:
        return [_voiceModeCard(t), _form.agentMode ? _plannerCard(t) : _modelCard(t)];
      case SettingsGroup.approval:
        return [
          _Card(t('settings.approval.cardTitle'), [
            _select('policy', t('settings.approval.policyLabel'), const ['review', 'auto', 'dry-run'], {
              'review': t('settings.approval.policyReview'),
              'auto': t('settings.approval.policyAuto'),
              'dry-run': t('settings.approval.policyDryRun'),
            }, (v) => _update(_form.copyWith(policy: v))),
            _Hint(t('settings.approval.hint')),
          ]),
          if ((widget.listGrants, widget.revokeGrants) case (final listGrants?, final revokeGrants?))
            _Card(t('settings.approval.grantsTitle'), [
              GrantList(
                key: const ValueKey('approval-grants'),
                listGrants: listGrants,
                revokeGrants: revokeGrants,
                available: widget.sidecarAlive,
                refreshKey: widget.running,
              ),
              _Hint(t('settings.approval.grantsHint')),
            ]),
          if ((widget.listRuns, widget.getRun) case (final listRuns?, final getRun?))
            _Card(t('settings.approval.historyTitle'), [
              ApprovalHistory(
                key: const ValueKey('approval-history'),
                listRuns: listRuns,
                getRun: getRun,
                available: widget.sidecarAlive,
                refreshKey: widget.running,
                onOpenRun: widget.onOpenRun,
              ),
              _Hint(t('settings.approval.historyHint')),
            ]),
        ];
      case SettingsGroup.desktop:
        return [
          _Card(t('settings.desktop.cardTitle'), [
            _summary([
              (t('settings.desktop.platform'), platformLabel(widget.platform), false),
              (t('settings.desktop.bridge'), widget.config?.bridge ?? 'auto', false),
              (t('settings.desktop.captureSource'), t('settings.desktop.captureSourceValue'), false),
              (t('settings.desktop.policy'), _policyLabel(widget.config?.policy ?? _form.policy, t), false),
            ]),
          ]),
          _Card(t('settings.desktop.actionFeedbackTitle'), [
            _select('actionFeedback', t('settings.desktop.actionFeedbackLabel'), actionFeedbackModes, {
              'auto': t('settings.desktop.actionFeedbackAuto'),
              'full': t('settings.desktop.actionFeedbackFull'),
              'subtle': t('settings.desktop.actionFeedbackSubtle'),
              'off': t('settings.desktop.actionFeedbackOff'),
            }, (v) => _update(_form.copyWith(actionFeedback: v)), hint: t('settings.desktop.actionFeedbackHint')),
          ]),
        ];
      case SettingsGroup.privacy:
        final dataDir = widget.dataDir.isNotEmpty ? widget.dataDir : (snapshot.dataDir ?? '—');
        final folderError = _localizedError(_folderError, t.locale);
        final logsError = _localizedError(_logsError, t.locale);
        return [
          _Card(t('settings.privacy.protectionTitle'), [
            _toggle(
              'contentProtection',
              t('settings.privacy.protectionLabel'),
              t('settings.privacy.protectionHint'),
              (v) => _update(_form.copyWith(contentProtection: v)),
            ),
          ]),
          _Card(t('settings.privacy.fileSearchTitle'), [
            _toggle(
              'fileSearch',
              t('settings.privacy.fileSearchLabel'),
              t('settings.privacy.fileSearchHint'),
              (v) => _update(_form.copyWith(fileSearch: v)),
            ),
          ]),
          _Card(t('settings.privacy.conversationsTitle'), [
            _toggle(
              'rememberConversations',
              t('settings.privacy.conversationsLabel'),
              t('settings.privacy.conversationsHint'),
              (v) => _update(_form.copyWith(rememberConversations: v)),
            ),
          ]),
          _Card(t('settings.privacy.dataTitle'), [
            Text(
              t('settings.privacy.dataDir'),
              style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: DiveColors.text),
            ),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              decoration: BoxDecoration(
                color: const Color(0x7308101E),
                border: Border.all(color: const Color(0xB3223352)),
                borderRadius: BorderRadius.circular(9),
              ),
              child: SelectableText(dataDir, style: mono(size: 10.5, color: DiveColors.header)),
            ),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                SmallButton(
                  key: const ValueKey('open-data-folder'),
                  label: t('settings.privacy.openDataFolder'),
                  onPressed: () => unawaited(_openFolder()),
                ),
                SmallButton(
                  key: const ValueKey('export-logs'),
                  label: t('settings.privacy.exportLogs'),
                  onPressed: widget.exportLogs == null || _exportingLogs ? null : () => unawaited(_exportLogs()),
                ),
              ],
            ),
            if (folderError != null) ErrorBanner(folderError),
            if (logsError != null) ErrorBanner(logsError),
            if (_logsMessage case final message?) _Hint(message),
            _Hint(t('settings.privacy.exportLogsHint')),
            _Hint(t('settings.privacy.dataHint')),
          ]),
        ];
      case SettingsGroup.about:
        return [
          _Card(t('settings.about.languageTitle'), [
            _select('language', t('settings.about.languageLabel'), languageSettings, {
              'system': t('settings.about.languageSystem'),
              'en': t('settings.about.languageEn'),
              'zh-CN': t('settings.about.languageZh'),
              'it': t('settings.about.languageIt'),
            }, (v) => _update(_form.copyWith(language: v)), hint: t('settings.about.languageHint')),
          ]),
          _Card(t('settings.about.cardTitle'), [
            _summary([
              (t('settings.about.runtimeVersion'), widget.config?.version ?? '—', true),
              (t('settings.about.desktopShell'), 'Flutter', false),
              (t('settings.about.release'), releaseLabel, false),
            ]),
            _linkRow(
              t('settings.about.repository'),
              'icodehq/icode-dive',
              repositoryUrl,
              key: const ValueKey('open-repository'),
              monospace: true,
            ),
            _Hint(t('settings.about.hint')),
            Align(
              alignment: Alignment.centerLeft,
              child: SmallButton(
                key: const ValueKey('open-onboarding'),
                label: t('settings.about.openOnboarding'),
                onPressed: widget.running ? null : widget.openOnboarding,
              ),
            ),
          ]),
        ];
    }
  }

  // ---------------------------------------------------------------- Model group

  Widget _voiceModeCard(Translator t) => _Card(t('settings.mode.cardTitle'), [
        _Hint(t('settings.mode.cardHint')),
        Semantics(
          label: t('settings.mode.aria'),
          child: _providerGrid([
            for (final mode in voiceModes)
              _ProviderCard(
                key: ValueKey('setting-voiceMode-$mode'),
                name: t('settings.mode.${mode}Title'),
                meta: t('settings.mode.${mode}Hint'),
                selected: _form.voiceMode == mode,
                onTap: () => _selectVoiceMode(mode),
              ),
          ]),
        ),
      ]);

  /// Agent mode: one provider plans, transcribes and speaks; Claude only plans
  /// and is paired with one that does the rest.
  Widget _plannerCard(Translator t) => _Card(t('settings.planner.cardTitle'), [
        _Hint(t('settings.planner.cardHint')),
        _Hint(t('flutter.planner.privacyHint')),
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              t('settings.agentProvider.choose'),
              style: const TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: DiveColors.header),
            ),
            const SizedBox(height: 8),
            Semantics(
              label: t('settings.agentProvider.aria'),
              child: _providerGrid([
                for (final provider in agentProviders)
                  _ProviderCard(
                    key: ValueKey('setting-agentProvider-$provider'),
                    name: t('settings.agentProvider.${provider}Name'),
                    meta: t('settings.agentProvider.${provider}Hint'),
                    selected: _form.agentProvider == provider,
                    onTap: () => _update(_form.withAgentProvider(provider, _hasKey)),
                  ),
              ]),
            ),
          ],
        ),
        ...switch (_form.agentProvider) {
          'deepseek' => _deepseekFields(t),
          'qwen' => _qwenFields(t),
          'claude' => _claudeFields(t),
          _ => _minimaxFields(t),
        },
        _microphoneField(t),
      ]);

  /// [speechOnly]: for Claude, just what the voice needs.
  List<Widget> _minimaxFields(Translator t, {bool speechOnly = false}) => [
        _agentKeyField(t, ApiKeyKind.planner),
        _textField(t, 'plannerBaseUrl', (v) => _form.copyWith(plannerBaseUrl: v), placeholder: defaultPlannerBaseUrl),
        if (!speechOnly)
          _grid([
            _textField(t, 'plannerModel', (v) => _form.copyWith(plannerModel: v), hint: false),
            _textField(t, 'ttsVoice', (v) => _form.copyWith(ttsVoice: v), hint: false),
          ]),
      ];

  List<Widget> _deepseekFields(Translator t, {bool speechOnly = false}) => [
        _agentKeyField(t, ApiKeyKind.deepseek),
        _textField(t, 'deepseekBaseUrl', (v) => _form.copyWith(deepseekBaseUrl: v),
            placeholder: defaultDeepseekBaseUrl),
        if (!speechOnly)
          _grid([
            _textField(t, 'deepseekModel', (v) => _form.copyWith(deepseekModel: v)),
            _textField(t, 'deepseekTtsVoice', (v) => _form.copyWith(deepseekTtsVoice: v)),
          ]),
      ];

  List<Widget> _qwenFields(Translator t, {bool speechOnly = false}) => [
        _agentKeyField(t, ApiKeyKind.qwen),
        _grid([
          _workspaceField(t, t('settings.field.qwenWorkspaceHint')),
          _regionField(t),
          if (!speechOnly) ...[
            _textField(t, 'qwenModel', (v) => _form.copyWith(qwenModel: v)),
            _effortField(t, 'qwenReasoningEffort', qwenReasoningEfforts, (v) => _form.copyWith(qwenReasoningEffort: v)),
            _textField(t, 'qwenAsrModel', (v) => _form.copyWith(qwenAsrModel: v)),
            _textField(t, 'qwenTtsModel', (v) => _form.copyWith(qwenTtsModel: v)),
            _textField(t, 'qwenTtsVoice', (v) => _form.copyWith(qwenTtsVoice: v)),
          ],
        ]),
      ];

  List<Widget> _claudeFields(Translator t) {
    final speech = _form.speechProvider;
    final problem = !_hasKey(ApiKeyKind.claude)
        ? 'settings.readiness.claudeKeyMissing'
        : speech == 'qwen' && _form.liveWorkspaceId.trim().isEmpty
            ? 'settings.readiness.addWorkspace'
            : !_hasKey(ApiKeyKind.of(speech))
                ? 'settings.readiness.speechKeyMissing'
                : null;
    return [
      _Hint(t('settings.claude.notLiveVerified')),
      _agentKeyField(t, ApiKeyKind.claude),
      _grid([
        _textField(t, 'claudeModel', (v) => _form.copyWith(claudeModel: v)),
        _effortField(t, 'claudeEffort', claudeEfforts, (v) => _form.copyWith(claudeEffort: v)),
        _textField(t, 'claudeBaseUrl', (v) => _form.copyWith(claudeBaseUrl: v), placeholder: defaultClaudeBaseUrl),
      ]),
      _select(
        'speechProvider',
        t('settings.field.speechProvider'),
        speechProviders,
        {for (final id in speechProviders) id: t('settings.speechProvider.${id}Option')},
        (v) => _update(_form.copyWith(speechProvider: v)),
        hint: t('settings.field.speechProviderHint'),
      ),
      ...switch (speech) {
        'deepseek' => _deepseekFields(t, speechOnly: true),
        'qwen' => _qwenFields(t, speechOnly: true),
        _ => _minimaxFields(t, speechOnly: true),
      },
      _Readiness(
        key: const ValueKey('claude-readiness'),
        tone: problem == null ? 'ready' : 'warn',
        text: t(problem ?? 'settings.readiness.ready'),
      ),
    ];
  }

  Widget _agentKeyField(Translator t, ApiKeyKind kind) => _secretField(
        t,
        kind,
        label: t('settings.field.${kind.entry}'),
        hint: t('settings.field.${kind.entry}Hint'),
      );

  /// The text field of an Agent mode setting, with its label and [hint].
  Widget _textField(
    Translator t,
    String field,
    AppSettings Function(String value) change, {
    String placeholder = '',
    bool hint = true,
  }) =>
      _labeled(
        t('settings.field.$field'),
        TextField(
          key: ValueKey('setting-$field'),
          controller: _texts[field],
          enableSuggestions: false,
          autocorrect: false,
          style: const TextStyle(color: DiveColors.text, fontSize: 12),
          cursorColor: DiveColors.accent,
          decoration: _inputDecoration(placeholder),
          onChanged: (value) => _update(change(value.trim())),
        ),
        hint: hint ? t('settings.field.${field}Hint') : null,
      );

  Widget _effortField(
    Translator t,
    String field,
    List<String> efforts,
    AppSettings Function(String value) change,
  ) =>
      _select(field, t('settings.field.$field'), efforts, const {}, (v) => _update(change(v)),
          hint: t('settings.field.${field}Hint'));

  /// The Qwen workspace and region, shared by both voice modes.
  Widget _workspaceField(Translator t, String hint) => _labeled(
        t('settings.field.workspaceId'),
        TextField(
          key: const ValueKey('setting-liveWorkspaceId'),
          controller: _workspace,
          enableSuggestions: false,
          autocorrect: false,
          style: const TextStyle(color: DiveColors.text, fontSize: 12),
          cursorColor: DiveColors.accent,
          decoration: _inputDecoration('ws-xxxxxxxx'),
        ),
        hint: hint,
      );

  Widget _regionField(Translator t) =>
      _select('liveRegion', t('settings.field.region'), const ['cn-beijing', 'cn-singapore'], {
        'cn-beijing': t('region.cnBeijing'),
        'cn-singapore': t('region.cnSingapore'),
      }, (v) => _update(_form.copyWith(liveRegion: v)));

  Widget _modelCard(Translator t) {
    final snapshot = widget.snapshot;
    final form = _form;
    LiveProviderInfo? selected;
    for (final provider in _providers) {
      if (provider.id == form.liveProvider) selected = provider;
    }
    final isQwen = form.liveProvider == 'qwen';
    final isMock = form.liveProvider == 'mock';
    final ordered = [..._providers]..sort((a, b) => (a.id == 'mock' ? 1 : 0) - (b.id == 'mock' ? 1 : 0));
    final keyReady = isMock || _hasKey(ApiKeyKind.live);
    final workspaceReady = !isQwen || form.liveWorkspaceId.trim().isNotEmpty;
    final savedJson = snapshot.settings.toJson();
    final formJson = form.toJson();
    final liveDirty = formJson['voiceMode'] != savedJson['voiceMode'] ||
        liveSettingFields.any((field) => formJson[field] != savedJson[field]) ||
        _secrets[ApiKeyKind.live]!.dirty;
    final tone = form.liveProvider.isEmpty
        ? 'idle'
        : !keyReady || !workspaceReady
            ? 'warn'
            : liveDirty
                ? 'warn'
                : 'ready';
    final almostDone = t('settings.readiness.almostDone');
    final ready = t('settings.readiness.ready');
    final statusText = form.liveProvider.isEmpty
        ? t('settings.readiness.chooseProvider')
        : isMock
            ? (liveDirty ? almostDone : ready)
            : !keyReady
                ? t('settings.readiness.pasteApiKey')
                : !workspaceReady
                    ? t('settings.readiness.addWorkspace')
                    : liveDirty
                        ? almostDone
                        : ready;

    final providersError = _localizedError(_providersError, t.locale);
    return _Card(t('settings.model.cardTitle'), [
      _Hint(t('settings.model.cardHint')),
      if (providersError != null) ErrorBanner(providersError),
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            t('settings.model.stepChooseProvider'),
            style: const TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: DiveColors.header),
          ),
          const SizedBox(height: 8),
          _providerGrid([
            for (final provider in ordered)
              _ProviderCard(
                key: ValueKey('setting-liveProvider-${provider.id}'),
                name: provider.name,
                meta: liveProviderSummary(provider.id, locale: t.locale),
                selected: form.liveProvider == provider.id,
                onTap: () => _selectProvider(provider.id),
              ),
            if (form.liveProvider.isNotEmpty && selected == null)
              _ProviderCard(
                key: const ValueKey('live-provider-unknown'),
                name: form.liveProvider,
                meta: t('settings.unknownProvider'),
                selected: true,
                unknown: true,
                trailing: SmallButton(
                  key: const ValueKey('clear-live-provider'),
                  label: t('common.clear'),
                  onPressed: () => _selectProvider(''),
                ),
              ),
          ]),
          if (_providers.isEmpty && widget.sidecarAlive && _providersError == null) ...[
            const SizedBox(height: 8),
            _Hint(t('settings.providersLoading')),
          ],
        ],
      ),
      if (selected != null) ...[
        _setupGuide(selected, t, isQwen: isQwen, isMock: isMock),
        if (isMock)
          _Hint(t('settings.mockNoCreds'))
        else
          _secretField(
            t,
            ApiKeyKind.live,
            label: t('settings.field.apiKey'),
            hint: t('settings.field.apiKeyHint'),
          ),
        if (isQwen) _workspaceField(t, t('settings.field.workspaceIdHint')),
        _microphoneField(t),
        _Readiness(key: const ValueKey('live-readiness'), tone: tone, text: statusText),
        _advanced(selected, t, isQwen: isQwen),
        Container(
          padding: const EdgeInsets.only(top: 10),
          decoration: const BoxDecoration(
            border: Border(top: BorderSide(color: Color(0xB32C4166))),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              _toggle(
                'liveSpeakReplies',
                t('settings.toggle.speakReplies'),
                t('settings.toggle.speakRepliesHint'),
                (v) => _update(_form.copyWith(liveSpeakReplies: v)),
                disabled: !selected.capabilities.audioOut,
              ),
              const SizedBox(height: 10),
              _toggle(
                'liveVideoEnabled',
                t('settings.toggle.seeScreen'),
                t('settings.toggle.seeScreenHint'),
                (v) => _update(_form.copyWith(liveVideoEnabled: v)),
                disabled: selected.capabilities.videoMode == 'none',
              ),
            ],
          ),
        ),
      ],
    ]);
  }

  /// The Microphone picker (SettingsView.tsx): System default, the saved
  /// device when it is no longer plugged in, then every input device.
  Widget _microphoneField(Translator t) {
    final current = _form.liveInputDeviceId;
    final options = <String>[''];
    final labels = <String, String>{'': t('settings.mic.systemDefault')};
    if (current.isNotEmpty && !_audioInputs.any((device) => device.id == current)) {
      options.add(current);
      labels[current] = t('settings.mic.unavailable', {'id': current});
    }
    for (final (index, device) in _audioInputs.indexed) {
      if (labels.containsKey(device.id)) continue;
      options.add(device.id);
      labels[device.id] =
          device.label.trim().isEmpty ? t('settings.mic.unnamed', {'index': index + 1}) : device.label;
    }
    return _select(
      'liveInputDeviceId',
      t('settings.field.microphone'),
      options,
      labels,
      (value) => _update(_form.copyWith(liveInputDeviceId: value)),
      hint: t('settings.field.microphoneHint'),
      trailing: SmallButton(
        key: const ValueKey('refresh-microphones'),
        label: t('settings.mic.refresh'),
        onPressed: () => unawaited(_loadAudioInputs(requestAccess: true)),
      ),
    );
  }

  Widget _providerGrid(List<Widget> cards) => LayoutBuilder(builder: (context, constraints) {
        const gap = 10.0;
        final columns = math.max(1, ((constraints.maxWidth + gap) / (220 + gap)).floor());
        final width = (constraints.maxWidth - gap * (columns - 1)) / columns;
        return Wrap(
          spacing: gap,
          runSpacing: gap,
          children: [for (final card in cards) SizedBox(width: width, child: card)],
        );
      });

  Widget _setupGuide(LiveProviderInfo provider, Translator t, {required bool isQwen, required bool isMock}) {
    final List<List<InlineSpan>> steps;
    if (isMock) {
      steps = [
        [TextSpan(text: t('settings.model.stepMock1'))],
        [TextSpan(text: t('settings.model.stepMock2'))],
      ];
    } else if (isQwen) {
      steps = [
        [
          TextSpan(text: t('settings.model.qwenStep1Prefix')),
          TextSpan(text: t('settings.model.qwenStep1Strong'), style: _strong),
          TextSpan(text: t('settings.model.qwenStep1Suffix')),
        ],
        [
          TextSpan(text: t('settings.model.qwenStep2Prefix')),
          TextSpan(text: t('settings.model.qwenStep2Strong'), style: _strong),
          TextSpan(text: t('settings.model.qwenStep2Mid')),
          TextSpan(text: 'ws-', style: mono(size: 11, color: DiveColors.monoText)),
          TextSpan(text: t('settings.model.qwenStep2Suffix')),
        ],
        [
          TextSpan(text: t('settings.model.qwenStep3Prefix')),
          TextSpan(text: t('settings.model.qwenStep3Strong'), style: _strong),
          TextSpan(text: t('settings.model.qwenStep3Suffix')),
        ],
      ];
    } else if (provider.id == 'claude') {
      steps = [
        [TextSpan(text: t('settings.model.claudeStep1'))],
        [
          TextSpan(text: t('settings.model.claudeStep2Prefix')),
          TextSpan(text: t('settings.model.claudeStep2Strong'), style: _strong),
          TextSpan(text: t('settings.model.claudeStep2Suffix')),
        ],
        [
          TextSpan(text: t('settings.model.claudeStep3Prefix')),
          const TextSpan(text: 'ICODE_DIVE_WHISPER_BIN', style: _strong),
          TextSpan(text: t('settings.model.claudeStep3And')),
          const TextSpan(text: 'ICODE_DIVE_WHISPER_MODEL', style: _strong),
          TextSpan(text: t('settings.model.claudeStep3Suffix')),
        ],
      ];
    } else {
      steps = [
        [TextSpan(text: t('settings.model.geminiStep1'))],
        [TextSpan(text: t('settings.model.geminiStep2'))],
      ];
    }
    const stepStyle = TextStyle(fontSize: 11.5, height: 1.45, color: Color(0xFFD6E2F5));
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: const Color(0x660C2B45),
        border: Border.all(color: const Color(0x407DD3FC)),
        borderRadius: BorderRadius.circular(11),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Wrap(
            alignment: WrapAlignment.spaceBetween,
            crossAxisAlignment: WrapCrossAlignment.center,
            spacing: 12,
            runSpacing: 6,
            children: [
              Text(
                t('settings.model.howToConnect', {'name': provider.name}),
                style: const TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                  color: Color(0xFFBAE6FD),
                ),
              ),
              Wrap(
                spacing: 12,
                runSpacing: 4,
                children: [
                  if ((provider.consoleUrl ?? '').isNotEmpty)
                    _linkButton(
                      t('common.openConsole'),
                      _external(provider.consoleUrl),
                      key: const ValueKey('open-live-console'),
                    ),
                  if ((provider.docsUrl ?? '').isNotEmpty)
                    _linkButton(
                      t('common.setupDocs'),
                      _external(provider.docsUrl),
                      key: const ValueKey('open-live-docs'),
                    ),
                ],
              ),
            ],
          ),
          const SizedBox(height: 8),
          for (var i = 0; i < steps.length; i++) ...[
            if (i > 0) const SizedBox(height: 4),
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                SizedBox(width: 18, child: Text('${i + 1}.', style: stepStyle)),
                Expanded(child: Text.rich(TextSpan(children: steps[i]), style: stepStyle)),
              ],
            ),
          ],
        ],
      ),
    );
  }

  Widget _advanced(LiveProviderInfo provider, Translator t, {required bool isQwen}) {
    final models = provider.models;
    final model = _form.liveModel;
    final modelOptions = <String>[
      if (models.isEmpty) model,
      if (model.isNotEmpty && models.isNotEmpty && !models.any((m) => m.id == model)) model,
      for (final m in models) m.id,
    ];
    final modelLabels = <String, String>{
      if (models.isEmpty) model: model.isEmpty ? t('settings.field.selectProviderFirst') : model,
      for (final m in models) m.id: (m.label ?? '').isNotEmpty ? m.label! : m.id,
    };
    return Container(
      padding: const EdgeInsets.only(top: 10),
      decoration: const BoxDecoration(
        border: Border(top: BorderSide(color: Color(0xB32C4166))),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Align(
            alignment: Alignment.centerLeft,
            child: HoverBox(
              key: const ValueKey('live-advanced'),
              onTap: () => setState(() => _advancedOpen = !_advancedOpen),
              builder: (hovered) => Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  AnimatedRotation(
                    turns: _advancedOpen ? 0.25 : 0,
                    duration: const Duration(milliseconds: 120),
                    child: const Text('▸', style: TextStyle(fontSize: 11.5, color: DiveColors.muted)),
                  ),
                  const SizedBox(width: 6),
                  Text(
                    isQwen ? t('settings.advanced.summaryModelRegion') : t('settings.advanced.summaryModel'),
                    style: TextStyle(
                      fontSize: 11.5,
                      fontWeight: FontWeight.w500,
                      color: hovered ? const Color(0xFFC8D6EA) : DiveColors.muted,
                    ),
                  ),
                ],
              ),
            ),
          ),
          if (_advancedOpen) ...[
            const SizedBox(height: 10),
            _grid([
              _select(
                'liveModel',
                t('settings.field.model'),
                modelOptions,
                modelLabels,
                (v) => _update(_form.copyWith(liveModel: v)),
                enabled: models.isNotEmpty,
              ),
              if (isQwen) _regionField(t),
            ]),
          ],
        ],
      ),
    );
  }

  Widget _secretField(
    Translator t,
    ApiKeyKind kind, {
    required String label,
    required String hint,
  }) {
    final secret = _secrets[kind]!;
    final configured = widget.snapshot.configuredKeys.contains(kind);
    final id = kind.name;
    final status = secret.clear
        ? t('settings.secret.willRemove')
        : secret.value.isNotEmpty
            ? t('settings.secret.newKey')
            : configured
                ? t('settings.secret.saved')
                : t('settings.secret.notConfigured');
    return _labeled(
      label,
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            status,
            key: ValueKey('$id-api-key-status'),
            style: TextStyle(
              fontSize: 11,
              color: secret.clear
                  ? DiveColors.amber
                  : configured
                      ? DiveColors.green
                      : DiveColors.muted,
            ),
          ),
          const SizedBox(height: 6),
          Row(
            children: [
              Expanded(
                child: TextField(
                  key: ValueKey('setting-${id}ApiKey'),
                  controller: secret.controller,
                  obscureText: !secret.show,
                  onChanged: (value) => setState(() {
                    if (value.isNotEmpty) secret.clear = false;
                  }),
                  enableSuggestions: false,
                  autocorrect: false,
                  style: const TextStyle(color: DiveColors.text, fontSize: 12),
                  cursorColor: DiveColors.accent,
                  decoration: _inputDecoration(configured
                      ? t('settings.secret.placeholderSaved')
                      : t('onboarding.field.apiKeyPlaceholder')),
                ),
              ),
              const SizedBox(width: 6),
              SmallButton(
                key: ValueKey('toggle-$id-api-key'),
                label: secret.show ? t('common.hide') : t('common.show'),
                onPressed: () => setState(() => secret.show = !secret.show),
              ),
              if (configured && !secret.clear) ...[
                const SizedBox(width: 6),
                SmallButton(
                  key: ValueKey('clear-$id-api-key'),
                  label: t('settings.secret.remove'),
                  onPressed: () => setState(() {
                    secret.controller.clear();
                    secret.clear = true;
                  }),
                ),
              ],
            ],
          ),
        ],
      ),
      hint: hint,
    );
  }

  // ------------------------------------------------------------------ Save bar

  Widget _saveBar(bool dirty, Translator t) {
    var status = t('settings.save.statusDefault');
    if (widget.running) {
      status = t('settings.save.statusRunning');
    } else if (_saving) {
      status = switch (_stage) {
        'restarting' => t('settings.save.restarting'),
        'saving' => t('settings.save.saving'),
        _ => t('settings.save.savingChanges'),
      };
    } else if (_stage == 'ready') {
      status = t('settings.save.ready');
    } else if (_stage == 'error') {
      status = t('settings.save.error');
    } else if (dirty) {
      status = t('settings.save.unsaved');
    }
    final saveMessage = _localizedError(_saveMessage, t.locale) ?? '';
    if (_stage == 'error' && saveMessage.isNotEmpty) status += ' · $saveMessage';
    final saveDisabled = _saving || widget.running || !dirty;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 12),
      decoration: const BoxDecoration(
        color: Color(0xD9080F1C),
        border: Border(top: BorderSide(color: Color(0xCC223352))),
      ),
      child: Row(
        children: [
          Expanded(
            child: Text(
              status,
              key: const ValueKey('settings-save-status'),
              style: TextStyle(
                fontSize: 11.5,
                color: _stage == 'error'
                    ? const Color(0xFFFECACA)
                    : (_stage == 'ready' ? DiveColors.green : DiveColors.muted),
              ),
            ),
          ),
          const SizedBox(width: 16),
          SmallButton(
            key: const ValueKey('discard-settings'),
            label: t('settings.discard'),
            onPressed: !dirty || _saving ? null : _discard,
          ),
          const SizedBox(width: 8),
          ConsoleButton(
            key: const ValueKey('save-settings'),
            label: _saving ? t('settings.save.saving') : t('settings.saveChanges'),
            kind: ConsoleButtonKind.primary,
            onPressed: saveDisabled ? null : () => unawaited(_save()),
          ),
        ],
      ),
    );
  }

  // ------------------------------------------------------------------- Helpers

  Widget _labeled(String label, Widget control, {String? hint}) => Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            label,
            style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: DiveColors.text),
          ),
          const SizedBox(height: 6),
          control,
          if (hint != null) ...[const SizedBox(height: 6), _Hint(hint)],
        ],
      );

  Widget _linkButton(String text, VoidCallback? onTap, {Key? key, bool monospace = false}) => HoverBox(
        key: key,
        onTap: onTap,
        builder: (hovered) => Text(
          text,
          style: (monospace ? mono(size: 11) : const TextStyle(fontSize: 12)).copyWith(
            color: DiveColors.accent,
            decoration: hovered && onTap != null ? TextDecoration.underline : TextDecoration.none,
            decorationColor: DiveColors.accent,
          ),
        ),
      );

  Widget _linkRow(String label, String text, String url, {Key? key, bool monospace = false}) => Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          MetaLabel(label),
          const SizedBox(height: 3),
          _linkButton(text, _external(url), key: key, monospace: monospace),
        ],
      );

  Widget _select(
    String field,
    String label,
    List<String> options,
    Map<String, String> labels,
    ValueChanged<String> onChanged, {
    bool enabled = true,
    String? placeholder,
    String? hint,
    Widget? trailing,
  }) {
    final value = '${_value(field)}';
    final dropdown = DropdownButtonFormField<String>(
        key: ValueKey('setting-$field-$value'),
        initialValue: options.contains(value) ? value : null,
        hint: placeholder == null
            ? null
            : Text(placeholder, style: const TextStyle(color: DiveColors.dim, fontSize: 12)),
        isExpanded: true,
        isDense: true,
        dropdownColor: const Color(0xFF0F1A2E),
        style: const TextStyle(color: DiveColors.text, fontSize: 12),
        iconEnabledColor: DiveColors.muted,
        iconDisabledColor: DiveColors.dim,
        decoration: _inputDecoration(null),
        items: [
          for (final option in options)
            DropdownMenuItem(
              value: option,
              child: Text(
                labels[option] ?? option,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(color: enabled ? DiveColors.text : DiveColors.dim, fontSize: 12),
              ),
            ),
        ],
        onChanged: enabled
            ? (selected) {
                if (selected != null) onChanged(selected);
              }
            : null,
    );
    return _labeled(
      label,
      trailing == null
          ? dropdown
          : Row(children: [Expanded(child: dropdown), const SizedBox(width: 8), trailing]),
      hint: hint,
    );
  }

  Widget _toggle(
    String field,
    String label,
    String hint,
    ValueChanged<bool> onChanged, {
    bool disabled = false,
  }) {
    final checked = _value(field) == true;
    final enabled = !disabled;
    return Opacity(
      opacity: enabled ? 1 : 0.6,
      child: HoverBox(
        key: ValueKey('setting-$field'),
        onTap: enabled ? () => onChanged(!checked) : null,
        builder: (_) => Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Padding(
              padding: const EdgeInsets.only(top: 1),
              child: _Toggle(checked: checked),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    label,
                    style: const TextStyle(
                      fontSize: 12,
                      fontWeight: FontWeight.w600,
                      color: DiveColors.text,
                    ),
                  ),
                  const SizedBox(height: 3),
                  _Hint(hint),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _grid(List<Widget> children) => LayoutBuilder(builder: (context, constraints) {
        final twoColumns = constraints.maxWidth >= 560;
        final width = twoColumns ? (constraints.maxWidth - 16) / 2 : constraints.maxWidth;
        return Wrap(
          spacing: 16,
          runSpacing: 14,
          children: [for (final child in children) SizedBox(width: width, child: child)],
        );
      });

  Widget _summary(List<(String, String, bool)> items) => LayoutBuilder(builder: (context, constraints) {
        final width = (constraints.maxWidth - 16) / 2;
        return Wrap(
          spacing: 16,
          runSpacing: 10,
          children: [
            for (final item in items)
              SizedBox(
                width: width,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    MetaLabel(item.$1),
                    const SizedBox(height: 3),
                    SelectableText(
                      item.$2,
                      style: item.$3
                          ? mono(size: 11, color: DiveColors.body)
                          : const TextStyle(fontSize: 12, color: DiveColors.body),
                    ),
                  ],
                ),
              ),
          ],
        );
      });

  static InputDecoration _inputDecoration(String? hint) {
    OutlineInputBorder border(Color color) => OutlineInputBorder(
          borderRadius: BorderRadius.circular(9),
          borderSide: BorderSide(color: color),
        );
    return InputDecoration(
      isDense: true,
      hintText: hint,
      hintStyle: const TextStyle(color: DiveColors.dim, fontSize: 12),
      filled: true,
      fillColor: DiveColors.inputBg,
      contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 11),
      border: border(DiveColors.inputBorder),
      enabledBorder: border(DiveColors.inputBorder),
      disabledBorder: border(DiveColors.inputBorder),
      focusedBorder: border(DiveColors.accentStrong),
    );
  }
}

class _Card extends StatelessWidget {
  const _Card(this.title, this.children);

  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
        decoration: cardDecoration().copyWith(borderRadius: BorderRadius.circular(14)),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              title.toUpperCase(),
              style: const TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w700,
                letterSpacing: 0.88,
                color: DiveColors.header,
              ),
            ),
            for (final child in children) ...[const SizedBox(height: 12), child],
          ],
        ),
      );
}

class _Hint extends StatelessWidget {
  const _Hint(this.text);

  final String text;

  @override
  Widget build(BuildContext context) =>
      Text(text, style: const TextStyle(fontSize: 11, height: 1.45, color: DiveColors.muted));
}

/// A `.live-provider-card` radio card.
class _ProviderCard extends StatelessWidget {
  const _ProviderCard({
    super.key,
    required this.name,
    required this.meta,
    required this.selected,
    this.unknown = false,
    this.onTap,
    this.trailing,
  });

  final String name;
  final String meta;
  final bool selected;
  final bool unknown;
  final VoidCallback? onTap;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) => HoverBox(
        onTap: onTap,
        builder: (hovered) {
          final hover = hovered && onTap != null;
          final borderColor = selected
              ? const Color(0xBF2DD4BF)
              : hover
                  ? const Color(0xFF4D6B9A)
                  : DiveColors.inputBorder;
          return AnimatedContainer(
            duration: const Duration(milliseconds: 120),
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
            decoration: BoxDecoration(
              color: selected
                  ? const Color(0x142DD4BF)
                  : hover
                      ? const Color(0xFF0E1A2E)
                      : DiveColors.inputBg,
              // Flutter has no dashed border; the unknown card keeps a solid one.
              border: Border.all(color: borderColor),
              borderRadius: BorderRadius.circular(11),
              boxShadow: selected
                  ? const [BoxShadow(color: Color(0x262DD4BF), spreadRadius: 1)]
                  : null,
            ),
            child: Row(
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        name,
                        style: const TextStyle(
                          fontSize: 12.5,
                          fontWeight: FontWeight.w600,
                          color: DiveColors.text,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        meta,
                        style: const TextStyle(fontSize: 10.5, height: 1.35, color: DiveColors.muted),
                      ),
                    ],
                  ),
                ),
                const SizedBox(width: 10),
                if (trailing != null)
                  trailing!
                else
                  Container(
                    width: 16,
                    height: 16,
                    alignment: Alignment.center,
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      border: Border.all(
                        color: selected ? DiveColors.accentStrong : const Color(0xFF4D6B9A),
                        width: 1.5,
                      ),
                    ),
                    child: selected
                        ? Container(
                            width: 8,
                            height: 8,
                            decoration: const BoxDecoration(
                              shape: BoxShape.circle,
                              color: DiveColors.accentStrong,
                            ),
                          )
                        : null,
                  ),
              ],
            ),
          );
        },
      );
}

/// The `.live-readiness` line under the credentials.
class _Readiness extends StatelessWidget {
  const _Readiness({super.key, required this.tone, required this.text});

  /// `idle`, `warn` or `ready`.
  final String tone;
  final String text;

  @override
  Widget build(BuildContext context) {
    final (border, background, color) = switch (tone) {
      'warn' => (const Color(0x59FBBF24), const Color(0x42583D0C), const Color(0xFFFCD34D)),
      'ready' => (const Color(0x6634D399), const Color(0x520C3B2D), const Color(0xFF6EE7B7)),
      _ => (const Color(0x478EA2C0), const Color(0xB30F192C), DiveColors.muted),
    };
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      decoration: BoxDecoration(
        color: background,
        border: Border.all(color: border),
        borderRadius: BorderRadius.circular(9),
      ),
      child: Row(
        children: [
          Container(
            width: 7,
            height: 7,
            decoration: BoxDecoration(shape: BoxShape.circle, color: color),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Text(text, style: TextStyle(fontSize: 11.5, height: 1.4, color: color)),
          ),
        ],
      ),
    );
  }
}

class _Toggle extends StatelessWidget {
  const _Toggle({required this.checked});

  final bool checked;

  @override
  Widget build(BuildContext context) => AnimatedContainer(
        duration: const Duration(milliseconds: 140),
        width: 34,
        height: 20,
        padding: const EdgeInsets.all(2),
        alignment: checked ? Alignment.centerRight : Alignment.centerLeft,
        decoration: BoxDecoration(
          color: checked ? const Color(0x472DD4BF) : DiveColors.inputBg,
          border: Border.all(color: checked ? DiveColors.accentStrong : DiveColors.inputBorder),
          borderRadius: BorderRadius.circular(999),
        ),
        child: Container(
          width: 14,
          height: 14,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: checked ? DiveColors.accent : const Color(0xFF93A9C8),
          ),
        ),
      );
}
