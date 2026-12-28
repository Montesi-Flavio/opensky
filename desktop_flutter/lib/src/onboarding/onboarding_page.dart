import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:record/record.dart';

import '../console/console_widgets.dart';
import '../console/title_bar.dart';
import '../i18n/errors.dart';
import '../i18n/i18n.dart';
import '../models.dart';
import '../settings.dart';
import '../theme.dart';
import 'onboarding_host.dart';

// Port of desktop/src/renderer/OnboardingApp.tsx: the first-run setup guide.
// Model → Environment → Safety → Done. The guide picks the voice mode, connects
// its model (an agent or a realtime provider), checks the desktop and picks the
// approval policy.

/// The step names, as catalog keys.
const onboardingSteps = [
  'onboarding.step.model',
  'onboarding.step.environment',
  'onboarding.step.safety',
  'onboarding.step.done',
];

const _policies = [
  (
    id: 'review',
    titleKey: 'onboarding.policy.review.title',
    descriptionKey: 'onboarding.policy.review.description',
  ),
  (
    id: 'auto',
    titleKey: 'onboarding.policy.auto.title',
    descriptionKey: 'onboarding.policy.auto.description',
  ),
  (
    id: 'dry-run',
    titleKey: 'onboarding.policy.dryRun.title',
    descriptionKey: 'onboarding.policy.dryRun.description',
  ),
];

const _regionKeys = {
  'cn-beijing': 'region.cnBeijing',
  'cn-singapore': 'region.cnSingapore',
};

/// The Claude planner models offered; any other saved one is kept.
const _claudeModels = {
  'claude-opus-5-6': 'claude-opus-5-6',
  'claude-opus-5-5': 'claude-opus-5-5 (ZDR)',
  'claude-sonnet-5-6': 'claude-sonnet-5-6',
};

/// The `language` setting values, with their label keys.
const _languageKeys = {
  'system': 'settings.about.languageSystem',
  'en': 'settings.about.languageEn',
  'zh-CN': 'settings.about.languageZh',
  'it': 'settings.about.languageIt',
};

/// The approval policy as shown in the summary (policyLabel in the renderer).
String _policyLabel(String policy, Translator t) => switch (policy) {
      'review' => t('settings.policy.review'),
      'auto' => t('settings.policy.auto'),
      'dry-run' => t('settings.policy.dryRun'),
      _ => policy.isEmpty ? '—' : policy,
    };

/// The reasons [defaultMicrophoneCheck] returns, with their catalog keys.
const _micProblemKeys = {
  'permission denied': 'flutter.onboarding.micPermissionDenied',
  'no input device found': 'flutter.onboarding.micNoInputDevice',
  'microphone check timed out': 'flutter.onboarding.micCheckTimedOut',
};

/// A microphone problem in the current language: known reasons are translated,
/// anything else is localized like any other error.
String _micProblemText(Object problem, Translator t) {
  final key = problem is String ? _micProblemKeys[problem] : null;
  return key != null ? t(key) : localizeErrorMessage(problem, t.locale);
}

enum CheckState { checking, ok, warn, fail }

class EnvCheck {
  const EnvCheck(this.state, this.detail);

  final CheckState state;
  final String detail;
}

/// Checks that a microphone can be opened. Returns null when one is there,
/// else the reason.
typedef MicrophoneCheck = Future<String?> Function();

Future<String?> defaultMicrophoneCheck() async {
  final recorder = AudioRecorder();
  try {
    if (!await recorder.hasPermission()) return 'permission denied';
    final devices = await recorder.listInputDevices();
    return devices.isEmpty ? 'no input device found' : null;
  } finally {
    unawaited(recorder.dispose());
  }
}

class OnboardingPage extends StatefulWidget {
  const OnboardingPage({
    super.key,
    required this.host,
    this.windowControls,
    this.microphoneCheck = defaultMicrophoneCheck,
    this.openExternal,
    this.platform = 'win32',
  });

  final OnboardingHost host;
  final WindowControls? windowControls;
  final MicrophoneCheck microphoneCheck;

  /// Opens the provider's console and setup docs in the browser.
  final Future<void> Function(String url)? openExternal;
  final String platform;

  @override
  State<OnboardingPage> createState() => OnboardingPageState();
}

@visibleForTesting
class OnboardingPageState extends State<OnboardingPage> {
  late SettingsSnapshot _snapshot;
  late AppSettings _form;
  final _keys = {for (final kind in ApiKeyKind.values) kind: TextEditingController()};
  final _workspaceId = TextEditingController();
  final _plannerBaseUrl = TextEditingController();
  final _deepseekBaseUrl = TextEditingController();
  final _scroll = ScrollController();

  List<LiveProviderInfo> _providers = const [];
  String? _providersError;
  bool _lastAlive = false;

  int _step = 0;
  String? _error;
  bool _saving = false;
  String _saveStage = 'idle';
  bool _finishing = false;
  final _shownKeys = <ApiKeyKind>{};

  bool _envCheckRunning = false;
  late Map<String, EnvCheck> _envChecks;

  int get step => _step;

  /// The page's language: the form's `language`, so a pick in the header
  /// switches the guide at once (and Finish saves it).
  Translator get _t => Translator(resolveLocale(_form.language, systemLocaleTag()));

  @override
  void initState() {
    super.initState();
    final app = widget.host.app;
    _snapshot = app.settingsSnapshot;
    _setForm(_snapshot.settings);
    final notChecked = EnvCheck(CheckState.checking, _t('onboarding.check.notChecked'));
    _envChecks = {'runtime': notChecked, 'screen': notChecked, 'microphone': notChecked};
    _workspaceId.addListener(_onWorkspaceText);
    _lastAlive = app.sidecarAlive;
    app.addListener(_onApp);
    if (app.config == null) unawaited(app.refreshConfig());
    unawaited(_loadProviders());
  }

  @override
  void dispose() {
    widget.host.app.removeListener(_onApp);
    for (final controller in [..._keys.values, _workspaceId, _plannerBaseUrl, _deepseekBaseUrl]) {
      controller.dispose();
    }
    _scroll.dispose();
    super.dispose();
  }

  void _onApp() {
    if (!mounted) return;
    final alive = widget.host.app.sidecarAlive;
    // Like the onStatus handler: a runtime that comes (back) up lists the
    // providers again.
    if (alive && !_lastAlive) unawaited(_loadProviders());
    _lastAlive = alive;
    setState(() {});
  }

  Future<void> _loadProviders() async {
    try {
      final providers = await widget.host.app.listLiveProviders();
      if (!mounted) return;
      setState(() {
        _providers = providers;
        _providersError = null;
        _autoSelectProvider();
      });
    } on Object catch (err) {
      if (mounted) setState(() => _providersError = localizeErrorMessage(err, _t.locale));
    }
  }

  /// With no saved provider, picks the first real one (mock is for tests). Agent
  /// mode needs none, unless a realtime key is already saved.
  void _autoSelectProvider() {
    if (_form.agentMode && !_snapshot.configuredKeys.contains(ApiKeyKind.live)) return;
    if (_providers.isEmpty || _form.liveProvider.isNotEmpty) return;
    final first = _providers.firstWhere((provider) => provider.id != 'mock', orElse: () => _providers.first);
    _form = _form.copyWith(liveProvider: first.id, liveModel: first.defaultModel);
  }

  void _setForm(AppSettings settings) {
    _form = settings;
    _workspaceId.removeListener(_onWorkspaceText);
    _workspaceId.text = settings.liveWorkspaceId;
    _workspaceId.addListener(_onWorkspaceText);
    _plannerBaseUrl.text = settings.plannerBaseUrl;
    _deepseekBaseUrl.text = settings.deepseekBaseUrl;
  }

  void _selectVoiceMode(String mode) {
    _update(_form.copyWith(voiceMode: mode));
    setState(_autoSelectProvider);
  }

  void _onWorkspaceText() {
    final normalized = normalizeWorkspaceIdInput(_workspaceId.text);
    if (normalized != _workspaceId.text) {
      // A pasted workspace URL keeps only its ws-… id.
      _workspaceId.value = TextEditingValue(
        text: normalized,
        selection: TextSelection.collapsed(offset: normalized.length),
      );
      return;
    }
    if (normalized != _form.liveWorkspaceId) _update(_form.copyWith(liveWorkspaceId: normalized));
  }

  bool _hasKey(ApiKeyKind kind) =>
      _snapshot.configuredKeys.contains(kind) || _keys[kind]!.text.trim().isNotEmpty;

  void _update(AppSettings next) => setState(() {
        _form = next;
        _error = null;
        _saveStage = 'idle';
      });

  void _selectProvider(String providerId) {
    final provider = _providerById(providerId);
    setState(() {
      _form = _form.copyWith(liveProvider: providerId, liveModel: provider?.defaultModel ?? '');
      _error = null;
    });
  }

  LiveProviderInfo? _providerById(String id) {
    for (final provider in _providers) {
      if (provider.id == id) return provider;
    }
    return null;
  }

  LiveProviderInfo? get _selectedProvider => _providerById(_form.liveProvider);

  bool get _isQwen => _form.liveProvider == 'qwen';
  bool get _isMock => _form.liveProvider == 'mock';

  void _goTo(int next) {
    setState(() {
      _error = null;
      _step = next;
    });
    if (_scroll.hasClients) _scroll.jumpTo(0);
    if (next == 1) unawaited(_runEnvironmentChecks());
  }

  // ---------------------------------------------------------------------------
  // Model step

  String _saveStageLabel() => switch (_saveStage) {
        'restarting' => _t('onboarding.save.restarting'),
        'saving' => _t('onboarding.save.saving'),
        _ => _t('onboarding.save.applying'),
      };

  Future<void> _applySettings(AppSettings next, {SecretUpdate? secret}) async {
    setState(() {
      _saving = true;
      _saveStage = 'saving';
      _error = null;
    });
    try {
      await widget.host.saveSettings(
        next,
        secret: secret,
        onProgress: (stage, [message]) {
          if (!mounted || !_saving) return;
          setState(() {
            _saveStage = stage;
            if (stage == 'error') {
              _error = message != null
                  ? localizeSidecarMessage(message, _t.locale)
                  : _t('onboarding.save.failed');
            }
          });
        },
      );
      if (!mounted) return;
      setState(() {
        _snapshot = widget.host.app.settingsSnapshot;
        _setForm(_snapshot.settings);
        for (final kind in secret?.keys.keys ?? const <ApiKeyKind>[]) {
          _keys[kind]!.clear();
          _shownKeys.remove(kind);
        }
        _saveStage = 'ready';
      });
    } on Object catch (err) {
      if (mounted) {
        setState(() {
          _saveStage = 'error';
          _error = localizeErrorMessage(err, _t.locale);
        });
      }
      rethrow;
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  String? _modelFormError() {
    final t = _t;
    final agent = _form.agentMode;
    if (!agent && _form.liveProvider.isEmpty) return t('onboarding.error.chooseProvider');
    if ((agent || !_isMock) && !_form.neededKeys.every(_hasKey)) return t('onboarding.error.pasteApiKey');
    final usesQwen = agent ? _form.effectiveSpeechProvider == 'qwen' : _isQwen;
    if (usesQwen && _form.liveWorkspaceId.trim().isEmpty) return t('onboarding.error.workspaceId');
    // The other rules (a malformed workspace or URL) are checked on save.
    return null;
  }

  Future<void> _modelContinue() async {
    if (_saving) return;
    final invalid = _modelFormError();
    if (invalid != null) {
      _showError(invalid);
      return;
    }
    try {
      await _applySettings(
        _form,
        // Only the keys of the selected providers.
        secret: SecretUpdate(keys: {
          for (final kind in _form.neededKeys)
            if (_keys[kind]!.text.trim().isNotEmpty) kind: _keys[kind]!.text.trim(),
        }).orNull,
      );
    } on Object {
      if (mounted) _showError(_error ?? _t('onboarding.save.failed'));
      return;
    }
    try {
      await widget.host.app.waitForRuntime();
    } on Object catch (err) {
      if (mounted) {
        final detail = localizeErrorMessage(err, _t.locale);
        _showError(detail.isEmpty ? _t('onboarding.runtimeDidNotRespond') : detail);
      }
      return;
    }
    if (mounted) _goTo(1);
  }

  /// Shows [message] in the banner at the top of the page and scrolls to it.
  void _showError(String message) {
    setState(() => _error = message);
    if (_scroll.hasClients) _scroll.jumpTo(0);
  }

  // ---------------------------------------------------------------------------
  // Environment step

  Future<void> _runEnvironmentChecks() async {
    if (_envCheckRunning) return;
    final t = _t;
    setState(() {
      _envCheckRunning = true;
      _envChecks = {
        'runtime': EnvCheck(CheckState.checking, t('onboarding.env.checkingRuntime')),
        'screen': EnvCheck(CheckState.checking, t('onboarding.env.checkingScreen')),
        'microphone': EnvCheck(CheckState.checking, t('onboarding.env.requestingMic')),
      };
    });
    final app = widget.host.app;

    EnvCheck runtime;
    try {
      await app.waitForRuntime();
      final pid = app.sidecarPid;
      runtime = EnvCheck(
        CheckState.ok,
        pid != null ? t('onboarding.env.runtimeOkPid', {'pid': pid}) : t('onboarding.env.runtimeOk'),
      );
    } on Object catch (err) {
      final detail = localizeErrorMessage(err, t.locale);
      runtime = EnvCheck(CheckState.fail, detail.isEmpty ? t('onboarding.env.runtimeFailed') : detail);
    }

    EnvCheck screen;
    try {
      final config = await app.requireClient().getConfig();
      app.config = config;
      final bridge = config.bridge ?? 'auto';
      screen = EnvCheck(
        CheckState.ok,
        bridge == 'mock' ? t('onboarding.env.screenMock') : t('onboarding.env.screenBridge', {'bridge': bridge}),
      );
    } on Object catch (err) {
      final detail = localizeErrorMessage(err, t.locale);
      screen = EnvCheck(CheckState.warn, detail.isEmpty ? t('onboarding.env.screenCouldNotCheck') : detail);
    }

    EnvCheck microphone;
    try {
      // Wrapped so the fallback below always matches Future<String?>, whatever
      // future the injected check returns.
      final Future<String?> check = Future(widget.microphoneCheck);
      final problem = await check.timeout(
        const Duration(seconds: 3),
        onTimeout: () => 'microphone check timed out',
      );
      microphone = problem == null
          ? EnvCheck(CheckState.ok, t('onboarding.env.micAvailable'))
          : EnvCheck(
              CheckState.warn,
              t('onboarding.env.micUnavailableDetail', {'detail': _micProblemText(problem, t)}),
            );
    } on Object catch (err) {
      microphone = EnvCheck(
        CheckState.warn,
        t('onboarding.env.micUnavailableDetail', {'detail': _micProblemText(err, t)}),
      );
    }

    if (!mounted) return;
    setState(() {
      _envChecks = {'runtime': runtime, 'screen': screen, 'microphone': microphone};
      _envCheckRunning = false;
    });
  }

  // ---------------------------------------------------------------------------
  // Done step

  Future<void> _finish() async {
    if (_finishing) return;
    setState(() {
      _finishing = true;
      _error = null;
    });
    try {
      await _applySettings(_form.copyWith(onboardingComplete: true));
      widget.host.finishOnboarding();
    } on Object {
      if (mounted) setState(() => _finishing = false);
    }
  }

  // ---------------------------------------------------------------------------
  // Layout

  @override
  Widget build(BuildContext context) {
    // The guide follows its own language pick, whatever the app's locale is.
    final t = _t;
    return DiveI18n(
      translator: t,
      child: DecoratedBox(
        decoration: const BoxDecoration(color: DiveColors.bg),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            _header(t),
            _progress(),
            Expanded(
              child: ListView(
                controller: _scroll,
                padding: const EdgeInsets.fromLTRB(22, 18, 22, 18),
                children: [
                  if (_error != null) ...[
                    _ErrorBox(_error!, key: const ValueKey('onboarding-error')),
                    const SizedBox(height: 12),
                  ],
                  ...switch (_step) {
                    0 => _modelStep(t),
                    1 => _environmentStep(t),
                    2 => _safetyStep(t),
                    _ => _doneStep(t),
                  },
                ],
              ),
            ),
            _footer(t),
          ],
        ),
      ),
    );
  }

  Widget _header(Translator t) {
    final controls = widget.windowControls;
    return Container(
      height: 58,
      decoration: const BoxDecoration(
        color: Color(0xFF070D19),
        border: Border(bottom: BorderSide(color: DiveColors.panelBorder)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Expanded(
            child: WindowDragArea(
              controls: controls,
              maximizable: false,
              child: Padding(
                padding: EdgeInsets.only(left: widget.platform == 'darwin' ? 78 : 18),
                child: Row(
                  children: [
                    const DiveMark(size: 30),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            t('app.title.setup'),
                            style: const TextStyle(
                              fontSize: 14,
                              fontWeight: FontWeight.w700,
                              color: DiveColors.text,
                            ),
                          ),
                          Text(
                            t(onboardingSteps[_step]),
                            key: const ValueKey('onboarding-step-name'),
                            style: const TextStyle(fontSize: 11, color: DiveColors.muted),
                          ),
                        ],
                      ),
                    ),
                    _LanguageSelect(
                      key: const ValueKey('onboarding-language'),
                      value: _form.language,
                      onChanged: (language) => _update(_form.copyWith(language: language)),
                    ),
                    const SizedBox(width: 10),
                    Text(
                      t('onboarding.stepCount', {'current': _step + 1, 'total': onboardingSteps.length}),
                      style: mono(size: 10.5, color: DiveColors.muted),
                    ),
                    const SizedBox(width: 10),
                  ],
                ),
              ),
            ),
          ),
          if (controls != null)
            TitleBarButton(
              key: const ValueKey('onboarding-close'),
              tooltip: t('common.close'),
              icon: Icons.close_rounded,
              close: true,
              width: 46,
              onPressed: widget.host.closeOnboarding,
            ),
        ],
      ),
    );
  }

  Widget _progress() => SizedBox(
        height: 3,
        child: LayoutBuilder(
          builder: (context, constraints) => Align(
            alignment: Alignment.centerLeft,
            child: AnimatedContainer(
              duration: const Duration(milliseconds: 220),
              width: constraints.maxWidth * (_step + 1) / onboardingSteps.length,
              decoration: const BoxDecoration(
                gradient: LinearGradient(colors: [DiveColors.accentStrong, Color(0xFFA7F3D0)]),
              ),
            ),
          ),
        ),
      );

  Widget _lead(String text) => Padding(
        padding: const EdgeInsets.only(bottom: 12),
        child: Text(text, style: const TextStyle(fontSize: 13, height: 1.45, color: DiveColors.body)),
      );

  List<Widget> _modelStep(Translator t) {
    final selected = _selectedProvider;
    final ordered = [..._providers]
      ..sort((left, right) => (left.id == 'mock' ? 1 : 0) - (right.id == 'mock' ? 1 : 0));
    final open = widget.openExternal;
    return [
      _lead(t('onboarding.model.lead')),
      _OnboardingCard(
        title: t('settings.mode.cardTitle'),
        children: [
          for (final mode in voiceModes)
            _PolicyOption(
              key: ValueKey('mode-$mode'),
              title: t('settings.mode.${mode}Title'),
              description: t('settings.mode.${mode}Hint'),
              active: _form.voiceMode == mode,
              onTap: () => _selectVoiceMode(mode),
            ),
        ],
      ),
      const SizedBox(height: 12),
      if (_form.agentMode) _plannerCard(t) else _OnboardingCard(
        title: t('onboarding.model.cardTitle'),
        children: [
          if (_providersError != null) _ErrorBox(_providersError!),
          for (final provider in ordered)
            _PolicyOption(
              key: ValueKey('provider-${provider.id}'),
              title: provider.name,
              description: liveProviderSummary(
                provider.id,
                locale: t.locale,
                fallback: t('provider.summary.realtimeModel'),
              ),
              active: _form.liveProvider == provider.id,
              onTap: () => _selectProvider(provider.id),
            ),
          if (selected != null)
            Wrap(
              key: const ValueKey('provider-hint'),
              spacing: 8,
              runSpacing: 4,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                _Hint(
                  t(
                    _isMock
                        ? 'onboarding.model.mockHint'
                        : _isQwen
                            ? 'onboarding.model.qwenHint'
                            : _form.liveProvider == 'claude'
                                ? 'onboarding.model.claudeHint'
                                : 'onboarding.model.geminiHint',
                  ),
                ),
                if (selected.consoleUrl != null)
                  _LinkButton(
                    key: const ValueKey('open-console'),
                    label: t('common.openConsole'),
                    onTap: open == null ? null : () => unawaited(open(selected.consoleUrl!)),
                  ),
                if (selected.docsUrl != null)
                  _LinkButton(
                    key: const ValueKey('open-docs'),
                    label: t('common.setupDocs'),
                    onTap: open == null ? null : () => unawaited(open(selected.docsUrl!)),
                  ),
              ],
            ),
          if (selected != null && !_isMock) ...[
            _keyField(
              t,
              ApiKeyKind.live,
              label: t('onboarding.field.apiKey'),
              hint: t(
                _snapshot.configuredKeys.contains(ApiKeyKind.live)
                    ? 'onboarding.field.apiKeySavedHint'
                    : 'onboarding.field.apiKeyHint',
              ),
            ),
            if (_isQwen) ..._workspaceFields(t, t('onboarding.field.workspaceIdHint')),
          ],
          if (selected != null && selected.capabilities.videoMode != 'none')
            _ToggleOption(
              key: const ValueKey('onboarding-liveVideoEnabled'),
              title: t('onboarding.video.title'),
              description: t('onboarding.video.description', {'fps': _form.liveFps}),
              active: _form.liveVideoEnabled,
              onTap: () => _update(_form.copyWith(liveVideoEnabled: !_form.liveVideoEnabled)),
            ),
        ],
      ),
    ];
  }

  /// An API key input. The keys of Agent mode have their own [label] and [hint].
  Widget _keyField(Translator t, ApiKeyKind kind, {String? label, String? hint}) {
    final shown = _shownKeys.contains(kind);
    final live = kind == ApiKeyKind.live;
    return _Field(
      label: label ?? t('settings.field.${kind.entry}'),
      hint: hint ?? t('settings.field.${kind.entry}Hint'),
      child: Row(
        children: [
          Expanded(
            child: _input(
              _keys[kind]!,
              _snapshot.configuredKeys.contains(kind)
                  ? t('onboarding.field.apiKeyPlaceholderSaved')
                  : t('onboarding.field.apiKeyPlaceholder'),
              key: ValueKey(live ? 'onboarding-apiKey' : 'onboarding-${kind.entry}'),
              obscure: !shown,
            ),
          ),
          const SizedBox(width: 8),
          _OnboardingButton(
            key: ValueKey(live ? 'toggle-api-key' : 'toggle-${kind.name}-api-key'),
            label: shown ? t('common.hide') : t('common.show'),
            kind: _ButtonKind.secondary,
            onPressed: () => setState(() => shown ? _shownKeys.remove(kind) : _shownKeys.add(kind)),
          ),
        ],
      ),
    );
  }

  /// The Qwen workspace and region, shared by both voice modes.
  List<Widget> _workspaceFields(Translator t, String hint) => [
        _Field(
          label: t('onboarding.field.workspaceId'),
          hint: hint,
          child: _input(_workspaceId, 'ws-xxxxxxxx', key: const ValueKey('onboarding-liveWorkspaceId')),
        ),
        _Field(
          label: t('onboarding.field.region'),
          child: _dropdown(
            key: const ValueKey('onboarding-liveRegion'),
            value: _form.liveRegion,
            options: {for (final entry in _regionKeys.entries) entry.key: t(entry.value)},
            onChanged: (value) => _update(_form.copyWith(liveRegion: value)),
          ),
        ),
      ];

  /// Agent mode: one provider plans, transcribes and speaks; Claude only plans
  /// and is paired with one that does the rest.
  Widget _plannerCard(Translator t) => _OnboardingCard(
        title: t('settings.planner.cardTitle'),
        children: [
          _Hint(t('settings.planner.cardHint')),
          _Hint(t('flutter.planner.privacyHint')),
          for (final provider in agentProviders)
            _PolicyOption(
              key: ValueKey('agent-provider-$provider'),
              title: t('settings.agentProvider.${provider}Name'),
              description: t('settings.agentProvider.${provider}Hint'),
              active: _form.agentProvider == provider,
              onTap: () => _update(_form.withAgentProvider(provider, _hasKey)),
            ),
          if (_form.agentProvider == 'claude') ...[
            _Hint(t('settings.claude.notLiveVerified')),
            _keyField(t, ApiKeyKind.claude),
            _Field(
              label: t('settings.field.claudeModel'),
              hint: t('settings.field.claudeModelHint'),
              child: _dropdown(
                key: const ValueKey('onboarding-claudeModel'),
                value: _form.claudeModel,
                options: {
                  ..._claudeModels,
                  if (!_claudeModels.containsKey(_form.claudeModel)) _form.claudeModel: _form.claudeModel,
                },
                onChanged: (value) => _update(_form.copyWith(claudeModel: value)),
              ),
            ),
            _Field(
              label: t('settings.field.speechProvider'),
              hint: t('settings.field.speechProviderHint'),
              child: _dropdown(
                key: const ValueKey('onboarding-speechProvider'),
                value: _form.speechProvider,
                options: {for (final id in speechProviders) id: t('settings.speechProvider.${id}Option')},
                onChanged: (value) => _update(_form.copyWith(speechProvider: value)),
              ),
            ),
          ],
          ...switch (_form.effectiveSpeechProvider) {
            'deepseek' => [
                _keyField(t, ApiKeyKind.deepseek),
                _Field(
                  label: t('settings.field.deepseekBaseUrl'),
                  hint: t('settings.field.deepseekBaseUrlHint'),
                  child: _input(
                    _deepseekBaseUrl,
                    defaultDeepseekBaseUrl,
                    key: const ValueKey('onboarding-deepseekBaseUrl'),
                    onChanged: (value) => _update(_form.copyWith(deepseekBaseUrl: value.trim())),
                  ),
                ),
              ],
            'qwen' => [
                _keyField(t, ApiKeyKind.qwen),
                ..._workspaceFields(t, t('onboarding.field.qwenWorkspaceHint')),
              ],
            _ => [
                _keyField(t, ApiKeyKind.planner),
                _Field(
                  label: t('settings.field.plannerBaseUrl'),
                  hint: t('settings.field.plannerBaseUrlHint'),
                  child: _input(
                    _plannerBaseUrl,
                    defaultPlannerBaseUrl,
                    key: const ValueKey('onboarding-plannerBaseUrl'),
                    onChanged: (value) => _update(_form.copyWith(plannerBaseUrl: value.trim())),
                  ),
                ),
              ],
          },
        ],
      );

  List<Widget> _environmentStep(Translator t) {
    final config = widget.host.app.config;
    return [
      _lead(t('onboarding.env.lead')),
      _OnboardingCard(
        title: t('onboarding.env.cardTitle'),
        children: [
          for (final key in const ['runtime', 'screen', 'microphone'])
            _CheckRow(key: ValueKey('check-$key'), label: t('onboarding.check.$key'), check: _envChecks[key]!),
          Wrap(
            spacing: 10,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              _OnboardingButton(
                key: const ValueKey('check-all'),
                label: _envCheckRunning ? t('onboarding.env.checking') : t('onboarding.env.checkAll'),
                onPressed: _envCheckRunning ? null : () => unawaited(_runEnvironmentChecks()),
              ),
              if (config != null)
                _Hint(
                  t('onboarding.env.platformBridge', {'platform': widget.platform, 'bridge': config.bridge ?? 'auto'}),
                ),
            ],
          ),
        ],
      ),
    ];
  }

  List<Widget> _safetyStep(Translator t) {
    return [
      _lead(t('onboarding.safety.lead')),
      _OnboardingCard(
        title: t('onboarding.safety.cardTitle'),
        children: [
          for (final option in _policies)
            _PolicyOption(
              key: ValueKey('policy-${option.id}'),
              title: t(option.titleKey),
              description: t(option.descriptionKey),
              active: _form.policy == option.id,
              onTap: () => _update(_form.copyWith(policy: option.id)),
            ),
          _Hint(t('onboarding.safety.hint')),
        ],
      ),
    ];
  }

  List<Widget> _doneStep(Translator t) {
    final provider = _selectedProvider;
    Widget row(String label, Widget value) => Padding(
          padding: const EdgeInsets.symmetric(vertical: 6),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              SizedBox(width: 96, child: MetaLabel(label)),
              Expanded(child: value),
            ],
          ),
        );
    const valueStyle = TextStyle(fontSize: 12, color: DiveColors.body);
    String modelName(String model) => model.isEmpty ? t('onboarding.summary.defaultModel') : model;
    // The agent always speaks its answer and looks at the window when it needs to;
    // the two switches are the realtime model's.
    final speaks = _form.agentMode || _form.liveSpeakReplies;
    final sees = _form.agentMode || _form.liveVideoEnabled;
    final agentName = t('settings.agentProvider.${_form.agentProvider}Name');
    final speechName =
        _form.agentProvider == 'claude' ? t('settings.speechProvider.${_form.speechProvider}Name') : agentName;
    return [
      _OnboardingCard(
        title: '',
        children: [
          Center(
            child: Container(
              width: 52,
              height: 52,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: const Color(0x332DD4BF),
                border: Border.all(color: DiveColors.accentStrong),
              ),
              child: const Text('✓', style: TextStyle(fontSize: 24, color: DiveColors.accent)),
            ),
          ),
          Center(
            child: Text(
              t('onboarding.done.title'),
              style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w700, color: DiveColors.text),
            ),
          ),
          Center(
            child: Text(
              t('onboarding.done.subtitle'),
              textAlign: TextAlign.center,
              style: const TextStyle(fontSize: 12, height: 1.45, color: DiveColors.muted),
            ),
          ),
          Column(
            children: [
              row(
                t('onboarding.summary.mode'),
                Text(
                  _form.agentMode
                      ? t('onboarding.summary.modeAgent', {'provider': agentName})
                      : t('onboarding.summary.modeRealtime'),
                  key: const ValueKey('summary-mode'),
                  style: valueStyle,
                ),
              ),
              row(
                t('onboarding.summary.model'),
                Text(
                  _form.agentMode
                      ? '${modelName(_form.agentModel)} · ${t('onboarding.summary.speechStack', {'provider': speechName})}'
                      : '${provider?.name ?? _form.liveProvider} · ${modelName(_form.liveModel)}',
                  key: const ValueKey('summary-model'),
                  style: mono(size: 11.5, color: DiveColors.body),
                ),
              ),
              row(
                t('onboarding.summary.voice'),
                Text(
                  t(speaks ? 'onboarding.summary.voiceOn' : 'onboarding.summary.voiceOff'),
                  style: valueStyle,
                ),
              ),
              row(
                t('onboarding.summary.screen'),
                Text(
                  t(sees ? 'onboarding.summary.screenOn' : 'onboarding.summary.screenOff'),
                  style: valueStyle,
                ),
              ),
              row(
                t('onboarding.summary.approval'),
                Text(_policyLabel(_form.policy, t), style: mono(size: 11.5, color: DiveColors.body)),
              ),
            ],
          ),
          _Hint(t('onboarding.done.hint')),
          if (!_form.agentMode && _isMock) _Hint(t('onboarding.done.demoHint')),
        ],
      ),
    ];
  }

  Widget _footer(Translator t) {
    final busy = _saving || _finishing;
    final List<Widget> actions = [
      if (_saving) ...[
        Text(
          _saveStageLabel(),
          key: const ValueKey('onboarding-save-status'),
          style: const TextStyle(fontSize: 11.5, color: DiveColors.muted),
        ),
        const SizedBox(width: 10),
      ],
      switch (_step) {
        0 => _OnboardingButton(
            key: const ValueKey('model-continue'),
            label: _saving ? _saveStageLabel() : t('common.continue'),
            kind: _ButtonKind.primary,
            onPressed: _saving || (!_form.agentMode && _form.liveProvider.isEmpty) ? null : () => unawaited(_modelContinue()),
          ),
        1 => _OnboardingButton(
            key: const ValueKey('environment-continue'),
            label: t('common.continue'),
            kind: _ButtonKind.primary,
            onPressed: () => _goTo(2),
          ),
        2 => _OnboardingButton(
            key: const ValueKey('safety-continue'),
            label: t('common.continue'),
            kind: _ButtonKind.primary,
            onPressed: () => _goTo(3),
          ),
        _ => _OnboardingButton(
            key: const ValueKey('finish-onboarding'),
            label: _finishing ? t('onboarding.finishing') : t('onboarding.finish'),
            kind: _ButtonKind.primary,
            onPressed: busy ? null : () => unawaited(_finish()),
          ),
      },
    ];
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 12),
      decoration: const BoxDecoration(
        color: Color(0xD9080F1C),
        border: Border(top: BorderSide(color: Color(0xCC223352))),
      ),
      child: Row(
        children: [
          if (_step > 0)
            _OnboardingButton(
              key: const ValueKey('onboarding-back'),
              label: t('common.back'),
              kind: _ButtonKind.secondary,
              onPressed: busy ? null : () => _goTo(_step - 1),
            )
          else
            Expanded(
              child: Text(
                t('onboarding.footer.hint'),
                style: const TextStyle(fontSize: 11, color: DiveColors.muted),
              ),
            ),
          if (_step > 0) const Spacer(),
          ...actions,
        ],
      ),
    );
  }

  Widget _input(
    TextEditingController controller,
    String placeholder, {
    Key? key,
    bool obscure = false,
    ValueChanged<String>? onChanged,
  }) =>
      TextField(
        key: key,
        controller: controller,
        onChanged: onChanged,
        obscureText: obscure,
        enableSuggestions: !obscure,
        autocorrect: false,
        style: const TextStyle(color: DiveColors.text, fontSize: 12.5),
        cursorColor: DiveColors.accent,
        decoration: _decoration(placeholder),
      );

  Widget _dropdown({
    Key? key,
    required String value,
    required Map<String, String> options,
    required ValueChanged<String> onChanged,
  }) =>
      DropdownButtonFormField<String>(
        key: key ?? ValueKey('dropdown-$value'),
        initialValue: options.containsKey(value) ? value : null,
        isExpanded: true,
        isDense: true,
        dropdownColor: const Color(0xFF0F1A2E),
        style: const TextStyle(color: DiveColors.text, fontSize: 12.5),
        iconEnabledColor: DiveColors.muted,
        decoration: _decoration(null),
        items: [
          for (final entry in options.entries) DropdownMenuItem(value: entry.key, child: Text(entry.value)),
        ],
        onChanged: (selected) {
          if (selected != null) onChanged(selected);
        },
      );

  static InputDecoration _decoration(String? hint) {
    OutlineInputBorder border(Color color) => OutlineInputBorder(
          borderRadius: BorderRadius.circular(9),
          borderSide: BorderSide(color: color),
        );
    return InputDecoration(
      isDense: true,
      hintText: hint,
      hintStyle: const TextStyle(color: DiveColors.dim, fontSize: 12.5),
      filled: true,
      fillColor: DiveColors.inputBg,
      contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 11),
      border: border(DiveColors.inputBorder),
      enabledBorder: border(DiveColors.inputBorder),
      focusedBorder: border(DiveColors.accentStrong),
    );
  }
}

/// `.onboarding-language-select`: the compact language pick in the header.
class _LanguageSelect extends StatelessWidget {
  const _LanguageSelect({super.key, required this.value, required this.onChanged});

  final String value;
  final ValueChanged<String> onChanged;

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    final label = t('settings.about.languageLabel');
    const style = TextStyle(color: DiveColors.text, fontSize: 10.5);
    return Tooltip(
      message: label,
      child: Semantics(
        label: label,
        child: Container(
          width: 132,
          height: 26,
          padding: const EdgeInsets.only(left: 9, right: 4),
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: const Color(0xCC121E34),
            border: Border.all(color: DiveColors.inputBorder),
            borderRadius: BorderRadius.circular(999),
          ),
          child: DropdownButtonHideUnderline(
            child: DropdownButton<String>(
              value: _languageKeys.containsKey(value) ? value : 'system',
              isDense: true,
              isExpanded: true,
              iconSize: 16,
              iconEnabledColor: DiveColors.muted,
              dropdownColor: const Color(0xFF0F1A2E),
              borderRadius: BorderRadius.circular(9),
              focusColor: Colors.transparent,
              style: style,
              selectedItemBuilder: (context) => [
                for (final key in _languageKeys.values)
                  Align(
                    alignment: Alignment.centerLeft,
                    child: Text(t(key), overflow: TextOverflow.ellipsis, style: style),
                  ),
              ],
              items: [
                for (final entry in _languageKeys.entries)
                  DropdownMenuItem(
                    value: entry.key,
                    child: Text(t(entry.value), style: style.copyWith(fontSize: 12)),
                  ),
              ],
              onChanged: (selected) {
                if (selected != null && selected != value) onChanged(selected);
              },
            ),
          ),
        ),
      ),
    );
  }
}

class _OnboardingCard extends StatelessWidget {
  const _OnboardingCard({required this.title, required this.children});

  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
    decoration: cardDecoration().copyWith(borderRadius: BorderRadius.circular(14)),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (title.isNotEmpty)
          Text(
            title.toUpperCase(),
            style: const TextStyle(
              fontSize: 11,
              fontWeight: FontWeight.w700,
              letterSpacing: 0.88,
              color: DiveColors.header,
            ),
          ),
        for (var i = 0; i < children.length; i++) ...[
          if (i > 0 || title.isNotEmpty) const SizedBox(height: 12),
          children[i],
        ],
      ],
    ),
  );
}

class _Field extends StatelessWidget {
  const _Field({required this.label, required this.child, this.hint});

  final String label;
  final Widget child;
  final String? hint;

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Text(
        label,
        style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: DiveColors.text),
      ),
      const SizedBox(height: 6),
      child,
      if (hint != null) ...[const SizedBox(height: 6), _Hint(hint!)],
    ],
  );
}

class _Hint extends StatelessWidget {
  const _Hint(this.text);

  final String text;

  @override
  Widget build(BuildContext context) =>
      Text(text, style: const TextStyle(fontSize: 11, height: 1.45, color: DiveColors.muted));
}

/// A `settings-link-button`: opens a provider page in the browser.
class _LinkButton extends StatelessWidget {
  const _LinkButton({super.key, required this.label, this.onTap});

  final String label;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) => HoverBox(
    onTap: onTap,
    builder: (hovered) => Text(
      label,
      style: TextStyle(
        fontSize: 11,
        height: 1.45,
        color: DiveColors.accent,
        decoration: hovered ? TextDecoration.underline : TextDecoration.none,
        decorationColor: DiveColors.accent,
      ),
    ),
  );
}

class _ErrorBox extends StatelessWidget {
  const _ErrorBox(this.message, {super.key});

  final String message;

  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 9),
    decoration: BoxDecoration(
      color: const Color(0x387F1D1D),
      border: Border.all(color: const Color(0x59F87171)),
      borderRadius: BorderRadius.circular(9),
    ),
    child: SelectableText(
      message,
      style: const TextStyle(fontSize: 12, height: 1.45, color: Color(0xFFFECACA)),
    ),
  );
}

class _CheckRow extends StatelessWidget {
  const _CheckRow({super.key, required this.label, required this.check});

  final String label;
  final EnvCheck check;

  @override
  Widget build(BuildContext context) {
    final (glyph, color) = switch (check.state) {
      CheckState.checking => ('…', DiveColors.muted),
      CheckState.ok => ('✓', DiveColors.green),
      CheckState.warn => ('!', DiveColors.amber),
      CheckState.fail => ('✕', DiveColors.red),
    };
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          width: 22,
          height: 22,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            border: Border.all(color: color.withAlpha(0x99)),
            color: color.withAlpha(0x1F),
          ),
          child: Text(
            glyph,
            style: TextStyle(fontSize: 11, fontWeight: FontWeight.w700, color: color),
          ),
        ),
        const SizedBox(width: 10),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                label,
                style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: DiveColors.text),
              ),
              const SizedBox(height: 2),
              Text(check.detail, style: const TextStyle(fontSize: 11, height: 1.4, color: DiveColors.muted)),
            ],
          ),
        ),
      ],
    );
  }
}

class _PolicyOption extends StatelessWidget {
  const _PolicyOption({
    super.key,
    required this.title,
    required this.description,
    required this.active,
    required this.onTap,
  });

  final String title;
  final String description;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => HoverBox(
    onTap: onTap,
    builder: (hovered) => Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: active
            ? const Color(0x590E2C36)
            : (hovered ? const Color(0x800E1A2E) : const Color(0x660B1425)),
        border: Border.all(color: active ? const Color(0x995EEAD4) : const Color(0x8C223352)),
        borderRadius: BorderRadius.circular(10),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            width: 14,
            height: 14,
            margin: const EdgeInsets.only(top: 2),
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              border: Border.all(
                color: active ? DiveColors.accent : DiveColors.inputBorder,
                width: active ? 4 : 1.5,
              ),
            ),
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: DiveColors.text),
                ),
                const SizedBox(height: 2),
                Text(description, style: const TextStyle(fontSize: 11, height: 1.4, color: DiveColors.muted)),
              ],
            ),
          ),
        ],
      ),
    ),
  );
}

/// `.onboarding-toggle`: a switch card for an on/off setting.
class _ToggleOption extends StatelessWidget {
  const _ToggleOption({
    super.key,
    required this.title,
    required this.description,
    required this.active,
    required this.onTap,
  });

  final String title;
  final String description;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Semantics(
    toggled: active,
    child: HoverBox(
      onTap: onTap,
      builder: (hovered) => Container(
        padding: const EdgeInsets.all(10),
        decoration: BoxDecoration(
          color: active ? const Color(0x590E2C36) : const Color(0x6B0B1425),
          border: Border.all(
            color: active
                ? DiveColors.accentStrong
                : (hovered ? const Color(0xFF2F4A73) : const Color(0xA6223352)),
          ),
          borderRadius: BorderRadius.circular(10),
        ),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            AnimatedContainer(
              duration: const Duration(milliseconds: 140),
              width: 28,
              height: 16,
              margin: const EdgeInsets.only(top: 1),
              padding: const EdgeInsets.all(1),
              alignment: active ? Alignment.centerRight : Alignment.centerLeft,
              decoration: BoxDecoration(
                color: active ? const Color(0x592DD4BF) : const Color(0xFF2C4166),
                border: Border.all(color: active ? DiveColors.accent : const Color(0xFF3A5680)),
                borderRadius: BorderRadius.circular(999),
              ),
              child: Container(
                width: 12,
                height: 12,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: active ? DiveColors.accent : const Color(0xFFA9BBD6),
                ),
              ),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    title,
                    style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: DiveColors.text),
                  ),
                  const SizedBox(height: 2),
                  Text(description, style: const TextStyle(fontSize: 11, height: 1.4, color: DiveColors.muted)),
                ],
              ),
            ),
          ],
        ),
      ),
    ),
  );
}

enum _ButtonKind { normal, primary, secondary }

class _OnboardingButton extends StatelessWidget {
  const _OnboardingButton({super.key, required this.label, this.onPressed, this.kind = _ButtonKind.normal});

  final String label;
  final VoidCallback? onPressed;
  final _ButtonKind kind;

  @override
  Widget build(BuildContext context) {
    final enabled = onPressed != null;
    final primary = kind == _ButtonKind.primary;
    return Opacity(
      opacity: enabled ? 1 : 0.5,
      child: HoverBox(
        onTap: onPressed,
        builder: (hovered) => Container(
          height: 32,
          padding: const EdgeInsets.symmetric(horizontal: 14),
          alignment: Alignment.center,
          decoration: BoxDecoration(
            gradient: primary
                ? const LinearGradient(colors: [DiveColors.accentStrong, Color(0xFF14B8A6)])
                : null,
            color: primary ? null : (hovered && enabled ? const Color(0xFF13223A) : const Color(0xFF0E1A2E)),
            border: Border.all(color: primary ? Colors.transparent : DiveColors.inputBorder),
            borderRadius: BorderRadius.circular(9),
          ),
          child: Text(
            label,
            style: TextStyle(
              fontSize: 12,
              fontWeight: FontWeight.w600,
              color: primary ? const Color(0xFF042F2C) : DiveColors.text,
            ),
          ),
        ),
      ),
    );
  }
}
