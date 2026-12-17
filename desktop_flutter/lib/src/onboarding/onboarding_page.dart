import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:record/record.dart';

import '../console/console_widgets.dart';
import '../console/title_bar.dart';
import '../models.dart';
import '../settings.dart';
import '../theme.dart';
import 'onboarding_host.dart';

// Port of desktop/src/renderer/OnboardingApp.tsx: the first-run setup guide.
// Model → Environment → Safety → Done. One realtime model drives everything,
// so the guide connects it, checks the desktop and picks the approval policy.

const onboardingSteps = ['Model', 'Environment', 'Safety', 'Done'];

const _policies = [
  (
    id: 'review',
    title: 'Review side effects',
    description: 'Ask before every click, scroll, drag, type or other side-effect action.',
  ),
  (
    id: 'auto',
    title: 'Auto-run routine actions',
    description: 'Run normal actions automatically; sensitive shortcuts still require approval.',
  ),
  (
    id: 'dry-run',
    title: 'Dry-run only',
    description: 'Observe and plan without clicking or typing. Useful for safe inspection.',
  ),
];

const _regions = {
  'cn-beijing': 'Beijing (cn-beijing)',
  'cn-singapore': 'Singapore (cn-singapore)',
};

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
  final _apiKey = TextEditingController();
  final _workspaceId = TextEditingController();
  final _scroll = ScrollController();

  List<LiveProviderInfo> _providers = const [];
  String? _providersError;
  bool _lastAlive = false;

  int _step = 0;
  String? _error;
  bool _saving = false;
  String _saveStage = 'idle';
  bool _finishing = false;
  bool _showApiKey = false;

  bool _envCheckRunning = false;
  Map<String, EnvCheck> _envChecks = const {
    'runtime': EnvCheck(CheckState.checking, 'Not checked yet'),
    'screen': EnvCheck(CheckState.checking, 'Not checked yet'),
    'microphone': EnvCheck(CheckState.checking, 'Not checked yet'),
  };

  int get step => _step;

  @override
  void initState() {
    super.initState();
    final app = widget.host.app;
    _snapshot = app.settingsSnapshot;
    _setForm(_snapshot.settings);
    _workspaceId.addListener(_onWorkspaceText);
    _apiKey.addListener(_onApiKeyText);
    _lastAlive = app.sidecarAlive;
    app.addListener(_onApp);
    if (app.config == null) unawaited(app.refreshConfig());
    unawaited(_loadProviders());
  }

  @override
  void dispose() {
    widget.host.app.removeListener(_onApp);
    _apiKey.dispose();
    _workspaceId.dispose();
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
      if (mounted) setState(() => _providersError = '$err');
    }
  }

  /// With no saved provider, picks the first real one (mock is for tests).
  void _autoSelectProvider() {
    if (_providers.isEmpty || _form.liveProvider.isNotEmpty) return;
    final first = _providers.firstWhere((provider) => provider.id != 'mock', orElse: () => _providers.first);
    _form = _form.copyWith(liveProvider: first.id, liveModel: first.defaultModel);
  }

  void _setForm(AppSettings settings) {
    _form = settings;
    _workspaceId.removeListener(_onWorkspaceText);
    _workspaceId.text = settings.liveWorkspaceId;
    _workspaceId.addListener(_onWorkspaceText);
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

  void _onApiKeyText() => setState(() {});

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
        'restarting' => 'Restarting runtime…',
        'saving' => 'Saving…',
        _ => 'Applying settings…',
      };

  Future<void> _applySettings(AppSettings next, {String? apiKey}) async {
    final hasKey = apiKey != null && apiKey.isNotEmpty;
    setState(() {
      _saving = true;
      _saveStage = 'saving';
      _error = null;
    });
    try {
      await widget.host.saveSettings(
        next,
        secret: hasKey ? SecretUpdate.replace(apiKey) : null,
        onProgress: (stage, [message]) {
          if (!mounted || !_saving) return;
          setState(() {
            _saveStage = stage;
            if (stage == 'error') _error = message ?? 'Failed to save settings';
          });
        },
      );
      if (!mounted) return;
      setState(() {
        _snapshot = widget.host.app.settingsSnapshot;
        _setForm(_snapshot.settings);
        if (hasKey) {
          _apiKey.clear();
          _showApiKey = false;
        }
        _saveStage = 'ready';
      });
    } on Object catch (err) {
      if (mounted) {
        setState(() {
          _saveStage = 'error';
          _error = '$err';
        });
      }
      rethrow;
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  String? _modelFormError() {
    if (_form.liveProvider.isEmpty) return 'Choose a provider to continue.';
    if (!_isMock && !_snapshot.liveApiKeyConfigured && _apiKey.text.trim().isEmpty) {
      return 'Paste your API key to continue.';
    }
    if (_isQwen && _form.liveWorkspaceId.trim().isEmpty) {
      return 'Add your Workspace ID from Bailian (starts with ws-).';
    }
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
      await _applySettings(_form, apiKey: _apiKey.text.trim());
    } on Object {
      if (mounted) _showError(_error ?? 'Failed to save settings');
      return;
    }
    try {
      await widget.host.app.waitForRuntime();
    } on Object catch (err) {
      if (mounted) _showError('$err');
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
    setState(() {
      _envCheckRunning = true;
      _envChecks = const {
        'runtime': EnvCheck(CheckState.checking, 'Checking runtime…'),
        'screen': EnvCheck(CheckState.checking, 'Checking screen capture…'),
        'microphone': EnvCheck(CheckState.checking, 'Requesting microphone…'),
      };
    });
    final app = widget.host.app;

    EnvCheck runtime;
    try {
      await app.waitForRuntime();
      final pid = app.sidecarPid;
      runtime = EnvCheck(CheckState.ok, pid != null ? 'Sidecar online · pid $pid' : 'Sidecar online');
    } on Object catch (err) {
      runtime = EnvCheck(CheckState.fail, '$err');
    }

    EnvCheck screen;
    try {
      final config = await app.requireClient().getConfig();
      app.config = config;
      final bridge = config.bridge ?? 'auto';
      screen = EnvCheck(
        CheckState.ok,
        bridge == 'mock' ? 'Desktop bridge ready (mock)' : 'Active-window capture via $bridge bridge',
      );
    } on Object catch (err) {
      screen = EnvCheck(CheckState.warn, '$err');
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
          ? const EnvCheck(CheckState.ok, 'Microphone is available')
          : EnvCheck(CheckState.warn, 'Microphone unavailable — text input still works ($problem)');
    } on Object catch (err) {
      microphone = EnvCheck(CheckState.warn, 'Microphone unavailable — text input still works ($err)');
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
    return DecoratedBox(
      decoration: const BoxDecoration(color: DiveColors.bg),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          _header(),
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
                  0 => _modelStep(),
                  1 => _environmentStep(),
                  2 => _safetyStep(),
                  _ => _doneStep(),
                },
              ],
            ),
          ),
          _footer(),
        ],
      ),
    );
  }

  Widget _header() {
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
                          const Text(
                            'iCode Dive Setup',
                            style: TextStyle(
                              fontSize: 14,
                              fontWeight: FontWeight.w700,
                              color: DiveColors.text,
                            ),
                          ),
                          Text(
                            onboardingSteps[_step],
                            key: const ValueKey('onboarding-step-name'),
                            style: const TextStyle(fontSize: 11, color: DiveColors.muted),
                          ),
                        ],
                      ),
                    ),
                    Text(
                      'Step ${_step + 1} of ${onboardingSteps.length}',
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
              tooltip: 'Close',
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

  List<Widget> _modelStep() {
    final configured = _snapshot.liveApiKeyConfigured;
    final selected = _selectedProvider;
    final ordered = [..._providers]
      ..sort((left, right) => (left.id == 'mock' ? 1 : 0) - (right.id == 'mock' ? 1 : 0));
    final open = widget.openExternal;
    return [
      _lead(
        'Connect one realtime model. It listens to your voice, sees shared screen frames and calls harness '
        'tools.',
      ),
      _OnboardingCard(
        title: 'Realtime model',
        children: [
          if (_providersError != null) _ErrorBox(_providersError!),
          for (final provider in ordered)
            _PolicyOption(
              key: ValueKey('provider-${provider.id}'),
              title: provider.name,
              description: liveProviderSummary(provider.id, fallback: 'Realtime model'),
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
                  _isMock
                      ? 'Mock Live is built in for offline testing — no credentials or network needed.'
                      : _isQwen
                          ? 'In Alibaba Cloud Bailian, copy an API key and your Workspace ID (starts with ws-).'
                          : _form.liveProvider == 'claude'
                              ? 'Create an API key in the Claude Console. Claude is turn-based and replies in '
                                  'text; for voice input set ICODE_DIVE_WHISPER_BIN and ICODE_DIVE_WHISPER_MODEL '
                                  'to a local whisper.cpp.'
                              : 'Create an API key in Google AI Studio. No workspace or region is needed.',
                ),
                if (selected.consoleUrl != null)
                  _LinkButton(
                    key: const ValueKey('open-console'),
                    label: 'Open console ↗',
                    onTap: open == null ? null : () => unawaited(open(selected.consoleUrl!)),
                  ),
                if (selected.docsUrl != null)
                  _LinkButton(
                    key: const ValueKey('open-docs'),
                    label: 'Setup docs ↗',
                    onTap: open == null ? null : () => unawaited(open(selected.docsUrl!)),
                  ),
              ],
            ),
          if (selected != null && !_isMock) ...[
            _Field(
              label: 'API key',
              hint: configured
                  ? 'A key is saved securely on this device. Enter a new key to replace it.'
                  : 'Stored securely on this device with OS encryption.',
              child: Row(
                children: [
                  Expanded(
                    child: _input(
                      _apiKey,
                      configured ? '•••••••• saved securely' : 'Paste your API key',
                      key: const ValueKey('onboarding-apiKey'),
                      obscure: !_showApiKey,
                    ),
                  ),
                  const SizedBox(width: 8),
                  _OnboardingButton(
                    key: const ValueKey('toggle-api-key'),
                    label: _showApiKey ? 'Hide' : 'Show',
                    kind: _ButtonKind.secondary,
                    onPressed: () => setState(() => _showApiKey = !_showApiKey),
                  ),
                ],
              ),
            ),
            if (_isQwen) ...[
              _Field(
                label: 'Workspace ID',
                hint: 'Starts with ws-. You can also paste the workspace URL.',
                child: _input(_workspaceId, 'ws-xxxxxxxx', key: const ValueKey('onboarding-liveWorkspaceId')),
              ),
              _Field(
                label: 'Region',
                child: _dropdown(
                  key: const ValueKey('onboarding-liveRegion'),
                  value: _form.liveRegion,
                  options: _regions,
                  onChanged: (value) => _update(_form.copyWith(liveRegion: value)),
                ),
              ),
            ],
          ],
          if (selected != null && selected.capabilities.videoMode != 'none')
            _ToggleOption(
              key: const ValueKey('onboarding-liveVideoEnabled'),
              title: 'Let the model see my screen',
              description: 'Sends the active window to the realtime model at about ${_form.liveFps} FPS while a '
                  'session is running. Frames are not saved to disk. You can change this later in Settings → '
                  'Model.',
              active: _form.liveVideoEnabled,
              onTap: () => _update(_form.copyWith(liveVideoEnabled: !_form.liveVideoEnabled)),
            ),
        ],
      ),
    ];
  }

  List<Widget> _environmentStep() {
    final config = widget.host.app.config;
    return [
      _lead('Check that the runtime can run, see the desktop and hear your microphone.'),
      _OnboardingCard(
        title: 'Runtime & permissions',
        children: [
          for (final (key, label) in const [
            ('runtime', 'Runtime'),
            ('screen', 'Screen capture'),
            ('microphone', 'Microphone'),
          ])
            _CheckRow(key: ValueKey('check-$key'), label: label, check: _envChecks[key]!),
          Wrap(
            spacing: 10,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              _OnboardingButton(
                key: const ValueKey('check-all'),
                label: _envCheckRunning ? 'Checking…' : 'Check all',
                onPressed: _envCheckRunning ? null : () => unawaited(_runEnvironmentChecks()),
              ),
              if (config != null) _Hint('Platform: ${widget.platform} · bridge: ${config.bridge ?? 'auto'}'),
            ],
          ),
        ],
      ),
    ];
  }

  List<Widget> _safetyStep() {
    return [
      _lead('Decide how iCode Dive should handle actions that change your desktop.'),
      _OnboardingCard(
        title: 'Approval & safety',
        children: [
          for (final option in _policies)
            _PolicyOption(
              key: ValueKey('policy-${option.id}'),
              title: option.title,
              description: option.description,
              active: _form.policy == option.id,
              onTap: () => _update(_form.copyWith(policy: option.id)),
            ),
          const _Hint(
            'Review is recommended for a new install. Side-effect actions wait for Allow in the Dive Bar '
            'approval card or Confirm Pill.',
          ),
        ],
      ),
    ];
  }

  List<Widget> _doneStep() {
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
          const Center(
            child: Text(
              'Ready to dive',
              style: TextStyle(fontSize: 18, fontWeight: FontWeight.w700, color: DiveColors.text),
            ),
          ),
          const Center(
            child: Text(
              'Setup is complete. iCode Dive starts as the floating Dive Bar with a tray icon.',
              textAlign: TextAlign.center,
              style: TextStyle(fontSize: 12, height: 1.45, color: DiveColors.muted),
            ),
          ),
          Column(
            children: [
              row(
                'Model',
                Text(
                  '${provider?.name ?? _form.liveProvider} · ${_form.liveModel.isEmpty ? 'default' : _form.liveModel}',
                  key: const ValueKey('summary-model'),
                  style: mono(size: 11.5, color: DiveColors.body),
                ),
              ),
              row(
                'Voice',
                Text(_form.liveSpeakReplies ? 'Spoken replies on' : 'Text replies only', style: valueStyle),
              ),
              row(
                'Screen',
                Text(
                  _form.liveVideoEnabled ? 'Active window shared' : 'Screen sharing off',
                  style: valueStyle,
                ),
              ),
              row('Approval', Text(_form.policy, style: mono(size: 11.5, color: DiveColors.body))),
            ],
          ),
          const _Hint('Press the mic in the Dive Bar to start a realtime session, or type in the bar.'),
        ],
      ),
    ];
  }

  Widget _footer() {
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
            label: _saving ? _saveStageLabel() : 'Continue',
            kind: _ButtonKind.primary,
            onPressed: _saving || _form.liveProvider.isEmpty ? null : () => unawaited(_modelContinue()),
          ),
        1 => _OnboardingButton(
            key: const ValueKey('environment-continue'),
            label: 'Continue',
            kind: _ButtonKind.primary,
            onPressed: () => _goTo(2),
          ),
        2 => _OnboardingButton(
            key: const ValueKey('safety-continue'),
            label: 'Continue',
            kind: _ButtonKind.primary,
            onPressed: () => _goTo(3),
          ),
        _ => _OnboardingButton(
            key: const ValueKey('finish-onboarding'),
            label: _finishing ? 'Finishing…' : 'Finish',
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
              label: 'Back',
              kind: _ButtonKind.secondary,
              onPressed: busy ? null : () => _goTo(_step - 1),
            )
          else
            const Expanded(
              child: Text(
                'Settings stay local · API keys encrypted on this device',
                style: TextStyle(fontSize: 11, color: DiveColors.muted),
              ),
            ),
          if (_step > 0) const Spacer(),
          ...actions,
        ],
      ),
    );
  }

  Widget _input(TextEditingController controller, String placeholder, {Key? key, bool obscure = false}) =>
      TextField(
        key: key,
        controller: controller,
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
