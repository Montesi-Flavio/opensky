import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:record/record.dart';

import '../console/console_widgets.dart';
import '../console/title_bar.dart';
import '../models.dart';
import '../run_model.dart';
import '../settings.dart';
import '../theme.dart';
import 'onboarding_host.dart';

// Port of desktop/src/renderer/OnboardingApp.tsx (UI-4.1): the first-run setup
// guide. Model → Environment → Voice → Safety → Done.

const onboardingSteps = ['Model', 'Environment', 'Voice', 'Safety', 'Done'];

const dryRunPrompt = 'Look at the current window and show what you would do next. Do not change anything.';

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

String _lowerFirst(String value) => value.isEmpty ? value : '${value[0].toLowerCase()}${value.substring(1)}';

String _formatCheck(ModelCheckResult result) {
  if (!result.ok) {
    final detail = result.detail ?? '';
    return detail.isNotEmpty ? 'check failed · $detail' : 'check failed';
  }
  return [
    result.available ? 'available' : 'unavailable',
    switch (result.vision) {
      true => 'vision',
      false => 'no vision',
      null => 'vision unknown',
    },
    '${result.latencyMs}ms',
  ].join(' · ');
}

class OnboardingPage extends StatefulWidget {
  const OnboardingPage({
    super.key,
    required this.host,
    this.windowControls,
    this.microphoneCheck = defaultMicrophoneCheck,
    this.platform = 'win32',
  });

  final OnboardingHost host;
  final WindowControls? windowControls;
  final MicrophoneCheck microphoneCheck;
  final String platform;

  @override
  State<OnboardingPage> createState() => OnboardingPageState();
}

@visibleForTesting
class OnboardingPageState extends State<OnboardingPage> {
  late SettingsSnapshot _snapshot;
  late AppSettings _form;
  final _baseUrl = TextEditingController();
  final _model = TextEditingController();
  final _apiKey = TextEditingController();
  final _anthropicVersion = TextEditingController();
  final _scroll = ScrollController();
  final _dryRunKey = GlobalKey();

  int _step = 0;
  String? _error;
  bool _saving = false;
  String _saveStage = 'idle';
  bool _checking = false;
  ModelCheckResult? _checkResult;
  String? _checkError;
  bool _finishing = false;
  bool _showApiKey = false;

  bool _envCheckRunning = false;
  Map<String, EnvCheck> _envChecks = const {
    'runtime': EnvCheck(CheckState.checking, 'Not checked yet'),
    'screen': EnvCheck(CheckState.checking, 'Not checked yet'),
    'microphone': EnvCheck(CheckState.checking, 'Not checked yet'),
  };

  String? _voiceError;
  String _transcript = '';
  int? _voiceLatencyMs;
  int? _voiceDurationMs;
  int? _voiceReleaseAt;
  String _voiceMode = 'none';

  String _previewState = 'idle';
  PreviewEnd? _previewResult;
  final List<RunEvent> _previewActions = [];
  String? _previewId;
  bool _previewRunning = false;
  bool _previewFinished = false;

  StreamSubscription<OnboardingSignal>? _signals;

  int get step => _step;

  @override
  void initState() {
    super.initState();
    final app = widget.host.app;
    _snapshot = app.settingsSnapshot;
    var initial = _snapshot.settings;
    if (initial.provider == 'mock') initial = initial.copyWith(provider: 'openai-compatible');
    _setForm(initial);
    for (final controller in [_baseUrl, _model, _anthropicVersion]) {
      controller.addListener(_onText);
    }
    _apiKey.addListener(() => setState(() {}));
    app.addListener(_onApp);
    _signals = widget.host.onboardingSignals.listen(_onSignal);
  }

  @override
  void dispose() {
    widget.host.app.removeListener(_onApp);
    unawaited(_signals?.cancel());
    for (final controller in [_baseUrl, _model, _apiKey, _anthropicVersion]) {
      controller.dispose();
    }
    _scroll.dispose();
    super.dispose();
  }

  void _onApp() {
    if (mounted) setState(() {});
  }

  void _setForm(AppSettings settings) {
    _form = settings;
    void set(TextEditingController controller, String text) {
      controller.removeListener(_onText);
      controller.text = text;
      controller.addListener(_onText);
    }

    set(_baseUrl, settings.baseUrl);
    set(_model, settings.model);
    set(_anthropicVersion, settings.anthropicVersion);
  }

  void _onText() => _update(
    _form.copyWith(
      baseUrl: _baseUrl.text.trim(),
      model: _model.text.trim(),
      anthropicVersion: _anthropicVersion.text.trim(),
    ),
  );

  void _update(AppSettings next) => setState(() {
    _form = next;
    _error = null;
    _checkError = null;
    _checkResult = null;
    _saveStage = 'idle';
  });

  bool get _dirty => _form != _snapshot.settings || _apiKey.text.trim().isNotEmpty;

  VoiceState get _voiceState => widget.host.app.voiceState;

  void _onSignal(OnboardingSignal signal) {
    if (!mounted) return;
    switch (signal) {
      case OnboardingTranscript(:final text, :final durationMs, :final processingMs):
        final release = _voiceReleaseAt;
        setState(() {
          _voiceMode = 'voice';
          _transcript = text;
          _voiceError = null;
          _voiceLatencyMs =
              processingMs ?? (release != null ? DateTime.now().millisecondsSinceEpoch - release : null);
          _voiceDurationMs = durationMs;
        });
      case OnboardingVoiceError(:final message):
        setState(() => _voiceError = message);
      case OnboardingPtt(:final action):
        if (_step != 2) return;
        switch (action) {
          case 'pressed':
            unawaited(_startVoiceTest());
          case 'released':
            _stopVoiceTest();
          case 'stop':
            unawaited(widget.host.app.cancelVoice());
        }
      case OnboardingPreviewEvent(:final event):
        final id = _previewId;
        if (id != null && event.previewId != id) return;
        if (event.event.type == 'tool_call' && event.event.planned) {
          setState(() => _previewActions.add(event.event));
        }
      case OnboardingPreviewEnd(:final end):
        final id = _previewId;
        if (id != null && end.previewId != id) return;
        _previewFinished = true;
        _previewRunning = false;
        _previewId = null;
        setState(() {
          _previewResult = end;
          _previewState = (end.error ?? '').isNotEmpty && !end.cancelled ? 'error' : 'done';
        });
        WidgetsBinding.instance.addPostFrameCallback((_) {
          final context = _dryRunKey.currentContext;
          if (context != null && context.mounted) {
            unawaited(Scrollable.ensureVisible(context, duration: const Duration(milliseconds: 200)));
          }
        });
    }
  }

  void _goTo(int next) {
    if (_step == 2 && next != 2 && _voiceState != VoiceState.idle) {
      unawaited(widget.host.app.cancelVoice());
    }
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
    setState(() {
      _saving = true;
      _saveStage = 'saving';
      _error = null;
    });
    try {
      await widget.host.saveSettings(
        next,
        secret: apiKey != null && apiKey.isNotEmpty ? SecretUpdate.replace(apiKey) : null,
        onProgress: (stage, [message]) {
          if (!mounted) return;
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
        if (apiKey != null && apiKey.isNotEmpty) {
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

  String? _modelFormError(AppSettings form, String key) {
    if (form.model.trim().isEmpty) return 'Model is required.';
    return modelConnectionError(
      form.provider,
      form.baseUrl,
      hasApiKey: _snapshot.apiKeyConfigured || key.trim().isNotEmpty,
    );
  }

  Future<void> _checkConnection() async {
    if (_checking || _saving) return;
    final key = _apiKey.text.trim();
    final invalid = _modelFormError(_form, key);
    if (invalid != null) {
      setState(() {
        _checkResult = null;
        _checkError = invalid;
      });
      return;
    }
    setState(() {
      _checking = true;
      _checkResult = null;
      _checkError = null;
      _error = null;
    });
    try {
      if (_dirty || key.isNotEmpty) await _applySettings(_form, apiKey: key);
      await widget.host.app.waitForRuntime();
      final result = await widget.host.app.checkModel();
      if (mounted) setState(() => _checkResult = result);
    } on Object catch (err) {
      if (mounted) setState(() => _checkError = '$err');
    } finally {
      if (mounted) setState(() => _checking = false);
    }
  }

  Future<void> _modelContinue() async {
    if (_saving) return;
    setState(() => _error = null);
    final key = _apiKey.text.trim();
    final invalid = _modelFormError(_form, key);
    if (invalid != null) {
      setState(() => _checkError = invalid);
      return;
    }
    try {
      if (_dirty || key.isNotEmpty) await _applySettings(_form, apiKey: key);
      if (mounted) _goTo(1);
    } on Object {
      // The error banner is set by _applySettings.
    }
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
      final platform = widget.platform;
      final native = switch (platform) {
        'win32' => (label: 'Windows', bridge: 'windows'),
        'linux' => (label: 'Linux', bridge: 'linux'),
        'darwin' => (label: 'macOS', bridge: 'macos'),
        _ => null,
      };
      if (native == null) {
        screen = EnvCheck(CheckState.warn, 'No native desktop bridge for $platform');
      } else {
        final bridge = config.bridge ?? native.bridge;
        screen = EnvCheck(
          CheckState.ok,
          bridge == 'mock'
              ? '${native.label} bridge ready (mock test bridge)'
              : 'Active-window capture via $bridge bridge',
        );
      }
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
  // Voice step

  Future<void> _startVoiceTest() async {
    final app = widget.host.app;
    if (!app.sidecarAlive) {
      setState(() => _voiceError = 'Runtime is offline');
      return;
    }
    if (_voiceState != VoiceState.idle) return;
    setState(() {
      _voiceError = null;
      _transcript = '';
      _voiceLatencyMs = null;
      _voiceDurationMs = null;
    });
    _voiceReleaseAt = null;
    try {
      await app.startVoice();
    } on Object catch (err) {
      if (mounted) setState(() => _voiceError = '$err');
    }
  }

  void _stopVoiceTest() {
    if (_voiceState == VoiceState.listening) {
      _voiceReleaseAt = DateTime.now().millisecondsSinceEpoch;
      unawaited(widget.host.app.stopVoice());
    }
  }

  void _useTextOnly() {
    unawaited(widget.host.app.cancelVoice());
    setState(() => _voiceMode = 'text');
    _goTo(3);
  }

  // ---------------------------------------------------------------------------
  // Safety step

  Future<void> _runDryRun() async {
    if (_previewRunning) return;
    _previewRunning = true;
    _previewFinished = false;
    _previewId = null;
    setState(() {
      _previewState = 'running';
      _previewResult = null;
      _previewActions.clear();
      _error = null;
    });
    try {
      final result = await widget.host.startDryRunPreview(dryRunPrompt);
      if (!_previewFinished) _previewId = result.previewId;
    } on Object catch (err) {
      if (!_previewFinished && mounted) {
        _previewRunning = false;
        setState(() {
          _previewState = 'error';
          _previewResult = PreviewEnd(previewId: '', error: '$err', finishReason: 'error');
        });
      }
    }
  }

  // ---------------------------------------------------------------------------
  // Done step

  Future<void> _finish() async {
    if (_finishing) return;
    setState(() {
      _finishing = true;
      _error = null;
    });
    unawaited(widget.host.app.cancelVoice());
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
                if (_error != null) ...[_ErrorBox(_error!), const SizedBox(height: 12)],
                ...switch (_step) {
                  0 => _modelStep(),
                  1 => _environmentStep(),
                  2 => _voiceStep(),
                  3 => _safetyStep(),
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
                padding: const EdgeInsets.only(left: 18),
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
    final configured = _snapshot.apiKeyConfigured;
    return [
      _lead('Choose the planning model that will see the screen and decide what to do.'),
      _OnboardingCard(
        title: 'Model connection',
        children: [
          _Field(
            label: 'Protocol',
            child: _dropdown(
              key: const ValueKey('onboarding-provider'),
              value: _form.provider,
              options: const {
                'openai-compatible': 'OpenAI-compatible',
                'anthropic-compatible': 'Anthropic-compatible',
              },
              onChanged: (value) => _update(_form.copyWith(provider: value)),
            ),
          ),
          _Field(
            label: 'Base URL',
            child: _input(_baseUrl, 'https://api.example.com/v1', key: const ValueKey('onboarding-baseUrl')),
          ),
          _Field(
            label: 'Model',
            child: _input(_model, 'model-name', key: const ValueKey('onboarding-model')),
          ),
          _Field(
            label: 'API key',
            hint: configured ? 'A key is saved securely on this device. Enter a new key to replace it.' : 'Stored securely on this device with OS encryption. Never written to settings.json or logs.',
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
                  label: _showApiKey ? 'Hide' : 'Show',
                  kind: _ButtonKind.secondary,
                  onPressed: () => setState(() => _showApiKey = !_showApiKey),
                ),
              ],
            ),
          ),
          if (_form.provider == 'anthropic-compatible') ...[
            _Field(
              label: 'Auth scheme',
              child: _dropdown(
                value: _form.authScheme,
                options: const {'x-api-key': 'x-api-key', 'bearer': 'bearer'},
                onChanged: (value) => _update(_form.copyWith(authScheme: value)),
              ),
            ),
            _Field(label: 'Anthropic version', child: _input(_anthropicVersion, '2023-06-01')),
          ],
          Wrap(
            spacing: 10,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              _OnboardingButton(
                key: const ValueKey('check-connection'),
                label: _checking
                    ? 'Checking…'
                    : _saving
                    ? _saveStageLabel()
                    : 'Check connection',
                onPressed: _checking || _saving ? null : () => unawaited(_checkConnection()),
              ),
              if (_checkResult != null)
                Tooltip(
                  message: _checkResult!.detail ?? '',
                  child: _ResultText(_formatCheck(_checkResult!), ok: _checkResult!.healthy),
                ),
              if (_checkError != null) _ResultText(_checkError!, ok: false),
              if (_saveStage == 'ready' && _checkResult == null && _checkError == null)
                const _ResultText('Settings saved', ok: true),
            ],
          ),
          const _Hint(
            'Check connection saves these fields and restarts the runtime before testing the currently '
            'selected model.',
          ),
        ],
      ),
    ];
  }

  List<Widget> _environmentStep() {
    final config = widget.host.app.config;
    return [
      _lead('Check that the runtime can run and see the desktop. Nothing is clicked or typed here.'),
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
                label: _envCheckRunning ? 'Checking…' : 'Check all',
                onPressed: _envCheckRunning ? null : () => unawaited(_runEnvironmentChecks()),
              ),
              if (config != null) _Hint('Platform: ${widget.platform} · bridge: ${config.bridge ?? 'auto'}'),
            ],
          ),
          const _Hint(
            'Local tests use a controlled fixture window. Microphone is optional; you can use text input '
            'instead.',
          ),
        ],
      ),
    ];
  }

  List<Widget> _voiceStep() {
    final state = _voiceState;
    final listening = state == VoiceState.listening;
    final processing = state == VoiceState.processing;
    return [
      _lead('Hold push-to-talk and say “Ready”. You can also hold the button below.'),
      _OnboardingCard(
        title: 'Voice test',
        children: [
          const Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              Kbd('Ctrl'),
              Padding(
                padding: EdgeInsets.symmetric(horizontal: 5),
                child: Text('+', style: TextStyle(color: DiveColors.muted)),
              ),
              Kbd('Shift'),
              Padding(
                padding: EdgeInsets.symmetric(horizontal: 5),
                child: Text('+', style: TextStyle(color: DiveColors.muted)),
              ),
              Kbd('Space'),
            ],
          ),
          Listener(
            key: const ValueKey('hold-to-talk'),
            onPointerDown: (_) => unawaited(_startVoiceTest()),
            onPointerUp: (_) => _stopVoiceTest(),
            onPointerCancel: (_) => unawaited(widget.host.app.cancelVoice()),
            child: AnimatedContainer(
              duration: const Duration(milliseconds: 160),
              height: 56,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                color: listening
                    ? const Color(0x402DD4BF)
                    : processing
                    ? const Color(0x33A78BFA)
                    : const Color(0xFF0E1A2E),
                border: Border.all(
                  color: listening
                      ? DiveColors.accentStrong
                      : (processing ? const Color(0x99A78BFA) : DiveColors.inputBorder),
                ),
                borderRadius: BorderRadius.circular(14),
              ),
              child: Row(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  Icon(
                    listening ? Icons.graphic_eq_rounded : Icons.mic_none_rounded,
                    size: 18,
                    color: listening ? DiveColors.accent : DiveColors.header,
                  ),
                  const SizedBox(width: 8),
                  Text(
                    listening
                        ? 'Listening… release to finish'
                        : processing
                        ? 'Transcribing…'
                        : 'Hold to talk',
                    style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600, color: DiveColors.text),
                  ),
                ],
              ),
            ),
          ),
          if (_voiceError != null) _ErrorBox(_voiceError!),
          if (_transcript.isNotEmpty)
            Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const MetaLabel('Transcript'),
                const SizedBox(height: 4),
                Text(
                  '“$_transcript”',
                  key: const ValueKey('onboarding-transcript'),
                  style: const TextStyle(fontSize: 14, color: DiveColors.text),
                ),
                const SizedBox(height: 4),
                _Hint(
                  [
                    if (_voiceDurationMs != null) '${(_voiceDurationMs! / 1000).toStringAsFixed(1)}s audio',
                    if (_voiceLatencyMs != null) '${_voiceLatencyMs}ms processing',
                  ].join(' · '),
                ),
              ],
            ),
          if (_transcript.isEmpty && _voiceError == null)
            _Hint(
              'Local STT: ${_snapshot.whisper != null ? 'whisper.cpp available' : 'mock / external STT'}. '
              'You can skip this step and use text input only.',
            ),
        ],
      ),
    ];
  }

  List<Widget> _safetyStep() {
    final result = _previewResult;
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
            'Review is recommended for a new install. Side-effect actions will wait for Allow in the '
            'Confirm Pill or Dive Bar, and timeout automatically. You can change this later in Settings.',
          ),
        ],
      ),
      const SizedBox(height: 12),
      _OnboardingCard(
        key: _dryRunKey,
        title: 'Try a dry run',
        children: [
          _Hint(
            'This setup window hides briefly, the foreground window is observed once, and '
            '${_form.provider} plans what it would do. Planned clicks are marked on the target; nothing '
            'is clicked or typed, and nothing is saved to history.',
          ),
          Wrap(
            spacing: 10,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              _OnboardingButton(
                key: const ValueKey('run-dry-run'),
                label: switch (_previewState) {
                  'running' => 'Planning dry run…',
                  'done' => 'Run dry run again',
                  _ => 'Run a dry run',
                },
                onPressed: _previewState == 'running' || _saving || _finishing
                    ? null
                    : () => unawaited(_runDryRun()),
              ),
              if (_previewState == 'running')
                const _Hint('Waiting for the model · this window returns when the plan is ready'),
            ],
          ),
          if (_previewState == 'done' && result != null)
            Container(
              key: const ValueKey('dry-run-result'),
              padding: const EdgeInsets.all(10),
              decoration: BoxDecoration(
                color: const Color(0x33064E3B),
                border: Border.all(color: const Color(0x4034D399)),
                borderRadius: BorderRadius.circular(10),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '✓ ${(result.summary ?? '').isNotEmpty ? result.summary : 'Planned ${result.plannedCount} '
                              '${result.plannedCount == 1 ? 'step' : 'steps'}. Nothing was clicked or typed.'}',
                    style: const TextStyle(fontSize: 12, height: 1.45, color: Color(0xFFD1FAE5)),
                  ),
                  for (var i = 0; i < _previewActions.length; i++)
                    Padding(
                      padding: const EdgeInsets.only(top: 4, left: 6),
                      child: Text(
                        '${i + 1}. Would ${_lowerFirst(describeApprovalAction(_previewActions[i].name ?? 'tool', _previewActions[i].input))}',
                        style: const TextStyle(fontSize: 11.5, color: DiveColors.body),
                      ),
                    ),
                  if (result.plannedCount == 0) ...[
                    const SizedBox(height: 4),
                    const _Hint('The model did not plan any side-effect actions.'),
                  ],
                ],
              ),
            ),
          if (_previewState == 'error')
            _ErrorBox(
              'Dry run failed: ${(result?.error ?? '').isNotEmpty ? result!.error : 'unknown error'}',
            ),
          const _Hint('The foreground window is sent to your selected model for this check only.'),
        ],
      ),
    ];
  }

  List<Widget> _doneStep() {
    final voice = _voiceMode == 'voice' && _transcript.isNotEmpty
        ? _transcript
        : _voiceMode == 'text'
        ? 'Text input only'
        : 'Not tested yet';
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
              'Setup is complete. iCode Dive will start as the floating Dive Bar with a tray icon.',
              textAlign: TextAlign.center,
              style: TextStyle(fontSize: 12, height: 1.45, color: DiveColors.muted),
            ),
          ),
          Column(
            children: [
              row(
                'Model',
                Text(
                  '${_form.provider} · ${_form.model.isEmpty ? 'default' : _form.model}',
                  style: mono(size: 11.5, color: DiveColors.body),
                ),
              ),
              row('Voice', Text(voice, style: const TextStyle(fontSize: 12, color: DiveColors.body))),
              row('Approval', Text(_form.policy, style: mono(size: 11.5, color: DiveColors.body))),
              row(
                'Shortcuts',
                const Wrap(
                  spacing: 4,
                  runSpacing: 4,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    Kbd('Ctrl'),
                    Kbd('Alt'),
                    Kbd('Space'),
                    Text(' Dive Bar · ', style: TextStyle(fontSize: 11.5, color: DiveColors.muted)),
                    Kbd('Ctrl'),
                    Kbd('Shift'),
                    Kbd('Space'),
                    Text(' Push to talk', style: TextStyle(fontSize: 11.5, color: DiveColors.muted)),
                  ],
                ),
              ),
            ],
          ),
          const _Hint(
            'Open Console from the Dive Bar or tray for task history, provider settings and privacy controls.',
          ),
        ],
      ),
    ];
  }

  Widget _footer() {
    final busy = _saving || _finishing;
    final List<Widget> actions = switch (_step) {
      0 => [
        if (_saving) ...[
          Text(_saveStageLabel(), style: const TextStyle(fontSize: 11.5, color: DiveColors.muted)),
          const SizedBox(width: 10),
        ],
        _OnboardingButton(
          key: const ValueKey('model-continue'),
          label: 'Continue',
          kind: _ButtonKind.primary,
          onPressed: _saving || _checking ? null : () => unawaited(_modelContinue()),
        ),
      ],
      1 => [
        _OnboardingButton(
          key: const ValueKey('environment-continue'),
          label: 'Continue',
          kind: _ButtonKind.primary,
          onPressed: () => _goTo(2),
        ),
      ],
      2 => [
        _OnboardingButton(
          key: const ValueKey('use-text-only'),
          label: 'Use text only',
          kind: _ButtonKind.secondary,
          onPressed: _finishing ? null : _useTextOnly,
        ),
        const SizedBox(width: 8),
        _OnboardingButton(
          key: const ValueKey('voice-continue'),
          label: switch (_voiceState) {
            VoiceState.listening => 'Listening…',
            VoiceState.processing => 'Transcribing…',
            _ => 'Continue',
          },
          kind: _ButtonKind.primary,
          onPressed: _transcript.isEmpty || _voiceState != VoiceState.idle ? null : () => _goTo(3),
        ),
      ],
      3 => [
        _OnboardingButton(
          key: const ValueKey('safety-continue'),
          label: 'Continue',
          kind: _ButtonKind.primary,
          onPressed: _previewState == 'running' || busy ? null : () => _goTo(4),
        ),
      ],
      _ => [
        _OnboardingButton(
          key: const ValueKey('finish-onboarding'),
          label: busy ? _saveStageLabel() : 'Start using iCode Dive',
          kind: _ButtonKind.primary,
          onPressed: busy ? null : () => unawaited(_finish()),
        ),
      ],
    };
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
              label: 'Back',
              kind: _ButtonKind.secondary,
              onPressed: busy || _previewState == 'running' ? null : () => _goTo(_step - 1),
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
  }) => DropdownButtonFormField<String>(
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
  const _OnboardingCard({super.key, required this.title, required this.children});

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

class _ResultText extends StatelessWidget {
  const _ResultText(this.text, {required this.ok});

  final String text;
  final bool ok;

  @override
  Widget build(BuildContext context) =>
      Text(text, style: mono(size: 11, color: ok ? DiveColors.green : DiveColors.red));
}

class _ErrorBox extends StatelessWidget {
  const _ErrorBox(this.message);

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
