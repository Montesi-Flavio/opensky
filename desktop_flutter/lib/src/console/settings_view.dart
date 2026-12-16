import 'dart:async';

import 'package:material_ui/material_ui.dart';

import '../models.dart';
import '../settings.dart';
import '../settings_meta.dart';
import '../theme.dart';
import '../ui/widgets.dart';
import 'console_widgets.dart';

// Port of desktop/src/renderer/SettingsView.tsx.

typedef SaveSettings = Future<void> Function(
  AppSettings next,
  SecretUpdate? secret,
  void Function(String stage, [String? message]) onProgress,
);

/// Links the About card may open (same allowlist as the Electron shell's
/// OPEN_EXTERNAL handler).
const repositoryUrl = 'https://github.com/icodehq/icode-dive';
const websiteUrl = 'https://icodehq.vercel.app/';
const releaseLabel = 'v0.1.1';

const _shortcuts = [
  (keys: ['Ctrl', 'Shift', 'Space'], label: 'Push to talk', note: 'Windows global hook'),
  (keys: ['Ctrl', 'Alt', 'Space'], label: 'Show and focus the Dive Bar', note: null),
  (keys: ['Enter'], label: 'Allow', note: 'Confirm Pill focused'),
  (keys: ['Esc'], label: 'Deny', note: 'Confirm Pill focused'),
  (keys: ['Esc', 'Esc'], label: 'Emergency stop', note: 'Double-press while running'),
];

const _textFields = [
  'baseUrl',
  'model',
  'apiKey',
  'anthropicVersion',
  'maxTokens',
  'sttLanguage',
  'sttBaseUrl',
  'sttModel',
];

class SettingsView extends StatefulWidget {
  const SettingsView({
    super.key,
    required this.snapshot,
    required this.activeGroup,
    required this.dataDir,
    required this.sidecarAlive,
    required this.running,
    required this.voiceBusy,
    required this.config,
    required this.onDirtyGroupsChange,
    required this.onSave,
    required this.onSaved,
    required this.checkModel,
    required this.openDataFolder,
    this.openOnboarding,
    this.openExternal,
    this.pttSupported = true,
  });

  final SettingsSnapshot snapshot;
  final SettingsGroup activeGroup;
  final String dataDir;
  final bool sidecarAlive;
  final bool running;
  final bool voiceBusy;
  final ConfigView? config;
  final ValueChanged<List<SettingsGroup>> onDirtyGroupsChange;
  final SaveSettings onSave;
  final VoidCallback onSaved;
  final Future<ModelCheckResult> Function() checkModel;
  final Future<void> Function() openDataFolder;

  /// Re-runs the setup guide.
  final VoidCallback? openOnboarding;
  final Future<void> Function(String url)? openExternal;
  final bool pttSupported;

  @override
  State<SettingsView> createState() => SettingsViewState();
}

@visibleForTesting
class SettingsViewState extends State<SettingsView> {
  late AppSettings _form;
  final _text = <String, TextEditingController>{};
  bool _saving = false;
  String _stage = 'idle';
  String? _saveMessage;
  bool _checking = false;
  ModelCheckResult? _check;
  String? _checkError;
  String? _error;
  String? _folderError;
  bool _showApiKey = false;
  bool _clearApiKey = false;
  List<SettingsGroup> _reportedDirty = const [];

  @override
  void initState() {
    super.initState();
    for (final field in _textFields) {
      _text[field] = TextEditingController()..addListener(_onText);
    }
    _reset(widget.snapshot.settings);
  }

  @override
  void didUpdateWidget(SettingsView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.snapshot, widget.snapshot)) _reset(widget.snapshot.settings);
  }

  @override
  void dispose() {
    for (final controller in _text.values) {
      controller.dispose();
    }
    super.dispose();
  }

  void _reset(AppSettings settings) {
    _form = settings;
    _showApiKey = false;
    _clearApiKey = false;
    final json = settings.toJson();
    for (final field in _textFields) {
      final controller = _text[field]!;
      controller.removeListener(_onText);
      // The API key is never read back; the field only takes a new one.
      controller.text = field == 'apiKey' ? '' : '${json[field]}';
      controller.addListener(_onText);
    }
  }

  String get _apiKeyInput => _text['apiKey']!.text.trim();

  bool get _secretDirty => _apiKeyInput.isNotEmpty || _clearApiKey;

  void _onText() {
    String t(String key) => _text[key]!.text;
    setState(() {
      _form = _form.copyWith(
        baseUrl: t('baseUrl').trim(),
        model: t('model').trim(),
        anthropicVersion: t('anthropicVersion').trim(),
        maxTokens: int.tryParse(t('maxTokens').trim()) ?? 0,
        sttLanguage: t('sttLanguage').trim(),
        sttBaseUrl: t('sttBaseUrl').trim(),
        sttModel: t('sttModel').trim(),
      );
      if (t('apiKey').isNotEmpty) _clearApiKey = false;
      _touched();
    });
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
        _checkError = null;
        _folderError = null;
      });

  Future<void> _save() async {
    if (_saving || widget.running || widget.voiceBusy || _dirty.isEmpty) return;
    setState(() {
      _saving = true;
      _stage = 'saving';
      _saveMessage = null;
      _error = null;
    });
    try {
      final key = _apiKeyInput;
      final secret = _clearApiKey
          ? const SecretUpdate.remove()
          : key.isNotEmpty
              ? SecretUpdate.replace(key)
              : null;
      await widget.onSave(_form, secret, (stage, [message]) {
        if (!mounted) return;
        setState(() {
          _stage = stage;
          if (stage == 'error') _saveMessage = message;
        });
      });
      if (!mounted) return;
      setState(() {
        _text['apiKey']!.clear();
        _showApiKey = false;
        _clearApiKey = false;
        _check = null;
        _checkError = null;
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

  Future<void> _runCheck() async {
    if (!widget.sidecarAlive || _checking) return;
    final saved = widget.snapshot;
    final connectionError = modelConnectionError(
      saved.settings.provider,
      saved.settings.baseUrl,
      hasApiKey: saved.apiKeyConfigured,
    );
    if (connectionError != null) {
      setState(() {
        _check = null;
        _checkError = connectionError;
      });
      return;
    }
    setState(() {
      _checking = true;
      _checkError = null;
    });
    try {
      final result = await widget.checkModel();
      if (mounted) setState(() => _check = result);
    } on Object catch (err) {
      if (mounted) {
        setState(() {
          _check = null;
          _checkError = '$err';
        });
      }
    } finally {
      if (mounted) setState(() => _checking = false);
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

  @override
  Widget build(BuildContext context) {
    final dirty = _dirty;
    if (dirty.length != _reportedDirty.length || !dirty.every(_reportedDirty.contains)) {
      _reportedDirty = dirty;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) widget.onDirtyGroupsChange(dirty);
      });
    }
    final group = widget.activeGroup;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Expanded(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(24, 20, 24, 24),
            children: [
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          group.label,
                          style: const TextStyle(
                            fontSize: 20,
                            fontWeight: FontWeight.w700,
                            letterSpacing: -0.2,
                            color: Color(0xFFF0F5FF),
                          ),
                        ),
                        const SizedBox(height: 4),
                        Text(
                          group.description,
                          style: const TextStyle(fontSize: 12, height: 1.45, color: DiveColors.muted),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 14),
              if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 14)],
              Align(
                alignment: Alignment.topLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 780),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: _gap(_cards(group, dirty.isNotEmpty), 14),
                  ),
                ),
              ),
            ],
          ),
        ),
        _saveBar(dirty.isNotEmpty),
      ],
    );
  }

  static List<Widget> _gap(List<Widget> children, double gap) => [
        for (var i = 0; i < children.length; i++) ...[
          if (i > 0) SizedBox(height: gap),
          children[i],
        ],
      ];

  List<Widget> _cards(SettingsGroup group, bool dirty) {
    final snapshot = widget.snapshot;
    final saved = snapshot.settings;
    switch (group) {
      case SettingsGroup.general:
        return [
          _Card('Behavior', [
            _toggle(
              'autoSubmitVoice',
              'Automatically submit voice transcripts',
              'Send a finished voice transcript to the harness as soon as recording stops.',
              (v) => _update(_form.copyWith(autoSubmitVoice: v)),
            ),
          ]),
          _Card('Runtime at a glance', [
            _summary([
              ('Protocol', saved.provider, false),
              ('Model', saved.model.isEmpty ? '—' : saved.model, false),
              ('Policy', saved.policy, false),
              ('Speech-to-text', saved.sttProvider, false),
            ]),
            const _Hint(
              'Current saved runtime configuration. API keys are stored with OS encryption, never '
              'in settings.json.',
            ),
          ]),
          _Card('Setup guide', [
            const _Hint(
              'Re-run the model, environment, voice and safety walkthrough. Finishing returns to '
              'the Dive Bar.',
            ),
            Align(
              alignment: Alignment.centerLeft,
              child: SmallButton(
                key: const ValueKey('open-onboarding'),
                label: 'Open setup guide',
                onPressed: widget.running || widget.voiceBusy ? null : widget.openOnboarding,
              ),
            ),
          ]),
        ];
      case SettingsGroup.model:
        return [
          _Card('Provider', [
            _grid([
              _select(
                'provider',
                'Protocol',
                const ['openai-compatible', 'anthropic-compatible'],
                const {
                  'openai-compatible': 'OpenAI-compatible',
                  'anthropic-compatible': 'Anthropic-compatible',
                },
                (v) => _update(_form.copyWith(provider: v)),
                placeholder: 'Select protocol',
              ),
              _textField('baseUrl', 'Base URL', placeholder: 'https://api.example.com/v1'),
              _textField('model', 'Model', placeholder: 'model-name'),
              _apiKeyField(),
              if (_form.provider == 'anthropic-compatible') ...[
                _select('authScheme', 'Auth scheme (Anthropic)', authSchemes, const {},
                    (v) => _update(_form.copyWith(authScheme: v))),
                _textField('anthropicVersion', 'Anthropic version'),
              ],
              _textField('maxTokens', 'Max output tokens', numeric: true),
            ]),
          ]),
          _Card('Connection check', [
            Wrap(
              spacing: 9,
              runSpacing: 9,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                SmallButton(
                  label: _checking ? 'Checking…' : 'Check current model',
                  onPressed: widget.sidecarAlive && !_checking && !_saving ? _runCheck : null,
                ),
                if (_check != null)
                  Tooltip(
                    message: _check!.detail ?? '',
                    child: Text(
                      _check!.label,
                      style: mono(color: _check!.healthy ? DiveColors.green : DiveColors.red),
                    ),
                  ),
                if (_checkError != null) Text(_checkError!, style: mono(color: DiveColors.red)),
              ],
            ),
            _Hint(dirty
                ? 'Save changes first to test the new settings. Check tests the currently running runtime.'
                : 'Checks the currently running runtime configuration without saving.'),
          ]),
        ];
      case SettingsGroup.voice:
        final whisper = snapshot.whisper;
        return [
          _Card('Speech-to-text', [
            _grid([
              _select(
                'sttProvider',
                'STT provider',
                sttProviders,
                {
                  'auto': 'auto (local whisper when available)',
                  'local-whisper': whisper != null ? 'local-whisper' : 'local-whisper (not installed)',
                },
                (v) => _update(_form.copyWith(sttProvider: v)),
                disabled: whisper == null ? const {'local-whisper'} : const {},
              ),
              _textField(
                'sttLanguage',
                'Language',
                placeholder: 'auto / zh / en',
                hint: 'auto, zh, en, or another language code supported by the STT model.',
              ),
              _textField(
                'sttBaseUrl',
                'STT base URL',
                placeholder: 'http://127.0.0.1:8080/v1',
                hint: 'Only used for the openai-compatible STT provider.',
              ),
              _textField(
                'sttModel',
                'STT model',
                placeholder: 'whisper-large-v3-turbo',
                hint: 'Only used for the openai-compatible STT provider.',
              ),
            ]),
          ]),
          _Card('Local whisper.cpp', [
            if (whisper != null)
              _summary([
                ('Status', 'available', false),
                ('Model', whisper.model, true),
                ('Binary', whisper.binary, true),
              ], wideLast: true)
            else
              const _Hint(
                'Not installed. Run node sidecar/scripts/fetch-whisper.mjs --model base to download '
                'the managed whisper.cpp server and model.',
              ),
          ]),
        ];
      case SettingsGroup.approval:
        final policy = _value('policy');
        Widget option(String name, String text) {
          final active = policy == name;
          return Container(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
            decoration: BoxDecoration(
              color: active ? const Color(0x590E2C36) : const Color(0x660B1425),
              border: Border.all(color: active ? const Color(0x735EEAD4) : const Color(0x8C223352)),
              borderRadius: BorderRadius.circular(9),
            ),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                SizedBox(
                  width: 58,
                  child: Text(
                    name.toUpperCase(),
                    style: mono(
                      size: 10.5,
                      color: active ? DiveColors.accent : const Color(0xFFCBD5E1),
                      weight: FontWeight.w700,
                    ),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Text(
                    text,
                    style: TextStyle(
                      fontSize: 11.5,
                      height: 1.4,
                      color: active ? const Color(0xFFD7E9F4) : const Color(0xFFA9BCD8),
                    ),
                  ),
                ),
              ],
            ),
          );
        }

        return [
          _Card('Side-effect policy', [
            _grid([
              _select('policy', 'Policy mode', const ['review', 'auto', 'dry-run'], {
                'review': 'review — ask before every side-effect action',
                'auto': 'auto — run safe actions, ask for sensitive ones',
                'dry-run': 'dry-run — plan only, never act',
              }, (v) => _update(_form.copyWith(policy: v))),
            ]),
            option('review', 'Every side-effect action waits for Allow in the Confirm Pill or Dive Bar.'),
            option('auto', 'Routine actions run; sensitive shortcuts such as Win or Alt+F4 still ask first.'),
            option('dry-run', 'The harness plans and observes, but side-effect actions are always denied.'),
          ]),
          const _Card('Confirmation surfaces', [
            _Hint(
              'Approvals appear in the target-anchored Confirm Pill, inline in the Dive Bar, and as a '
              'fallback card in the Console. The Confirm Pill countdown defaults to 30 seconds and '
              'pauses while hovered.',
            ),
          ]),
        ];
      case SettingsGroup.desktop:
        return [
          _Card('Runtime environment', [
            _summary([
              ('Platform', 'Windows', false),
              ('Desktop bridge', widget.config?.bridge ?? 'auto', false),
              ('Capture source', 'Active window (foreground)', false),
              ('Runtime mode', widget.config?.mode ?? '—', false),
            ]),
          ]),
        ];
      case SettingsGroup.shortcuts:
        return [
          _Card('Push to talk', [
            _toggle(
              'pttEnabled',
              'Enable global push-to-talk',
              widget.pttSupported
                  ? 'Hold Ctrl+Shift+Space to record from anywhere.'
                  : 'Global push-to-talk is available when the desktop bridge supports it.',
              (v) => _update(_form.copyWith(pttEnabled: v)),
              disabled: !widget.pttSupported,
            ),
          ]),
          _Card('Keyboard reference', [
            for (var i = 0; i < _shortcuts.length; i++)
              Container(
                padding: EdgeInsets.only(top: i == 0 ? 0 : 9, bottom: 9),
                decoration: BoxDecoration(
                  border: i == 0
                      ? null
                      : const Border(top: BorderSide(color: Color(0x73223352))),
                ),
                child: Row(
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(_shortcuts[i].label, style: const TextStyle(fontSize: 12, color: DiveColors.body)),
                          if (_shortcuts[i].note != null)
                            Text(
                              _shortcuts[i].note!,
                              style: const TextStyle(fontSize: 10.5, color: DiveColors.muted),
                            ),
                        ],
                      ),
                    ),
                    Wrap(
                      spacing: 4,
                      children: [for (final key in _shortcuts[i].keys) Kbd(key)],
                    ),
                  ],
                ),
              ),
          ]),
        ];
      case SettingsGroup.privacy:
        return [
          _Card('Screen capture protection', [
            _toggle(
              'contentProtection',
              'Exclude iCode Dive windows from screen capture',
              'Keeps Dive Bar, Console, Dive Overlay and Confirm Pill out of model screenshots and '
                  'screen-sharing tools. Turn off for demos, recording, or remote troubleshooting.',
              (v) => _update(_form.copyWith(contentProtection: v)),
            ),
          ]),
          _Card('Local data', [
            const Text(
              'Data directory',
              style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: DiveColors.text),
            ),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              decoration: BoxDecoration(
                color: const Color(0x7308101E),
                border: Border.all(color: const Color(0xB3223352)),
                borderRadius: BorderRadius.circular(9),
              ),
              child: SelectableText(widget.dataDir, style: mono(size: 10.5, color: DiveColors.header)),
            ),
            Align(
              alignment: Alignment.centerLeft,
              child: SmallButton(label: 'Open data folder', onPressed: _openFolder),
            ),
            if (_folderError != null) ErrorBanner(_folderError!),
            const _Hint(
              'Run metadata, journals and screenshots stay on this machine. Clear history from the '
              'Tasks sidebar when you want to remove saved runs.',
            ),
          ]),
        ];
      case SettingsGroup.about:
        return [
          _Card('iCode Dive', [
            _summary([
              ('Runtime version', widget.config?.version ?? '—', true),
              ('Desktop shell', 'Flutter', false),
              ('Release', releaseLabel, false),
            ]),
            _linkRow('Repository', 'icodehq/icode-dive', repositoryUrl, monospace: true),
            _linkRow('Website', 'icodehq.vercel.app', websiteUrl),
            const _Hint(
              'Local-first, cross-platform computer-use runtime. API keys are encrypted with OS '
              'secure storage; settings are stored in settings.json next to the app data.',
            ),
          ]),
        ];
    }
  }

  Widget _saveBar(bool dirty) {
    var status = 'Changes are saved. Saving restarts the sidecar.';
    if (widget.running || widget.voiceBusy) {
      status = 'Wait for the active task or voice session to finish before saving.';
    } else if (_saving) {
      status = switch (_stage) {
        'restarting' => 'Restarting runtime…',
        'saving' => 'Saving…',
        _ => 'Saving changes…',
      };
    } else if (_stage == 'ready') {
      status = 'Saved · runtime restarted';
    } else if (_stage == 'error') {
      status = 'Save failed';
    } else if (dirty) {
      status = 'Unsaved changes';
    }
    if (_stage == 'error' && (_saveMessage ?? '').isNotEmpty) status += ' · $_saveMessage';
    final saveDisabled = _saving || widget.running || widget.voiceBusy || !dirty;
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
              style: TextStyle(
                fontSize: 11.5,
                color: _stage == 'error'
                    ? const Color(0xFFFECACA)
                    : (_stage == 'ready' ? DiveColors.green : DiveColors.muted),
              ),
            ),
          ),
          const SizedBox(width: 16),
          SmallButton(label: 'Discard', onPressed: !dirty || _saving ? null : _discard),
          const SizedBox(width: 8),
          ConsoleButton(
            label: _saving ? 'Saving…' : 'Save changes',
            kind: ConsoleButtonKind.primary,
            onPressed: saveDisabled ? null : () => unawaited(_save()),
          ),
        ],
      ),
    );
  }

  Widget _labeled(String field, String label, Widget control, {String? hint}) => Column(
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

  Widget _apiKeyField() {
    final configured = widget.snapshot.apiKeyConfigured;
    final status = _clearApiKey
        ? 'Saved key will be removed when you save.'
        : configured
            ? 'Configured securely'
            : 'Not configured';
    return _labeled(
      'apiKey',
      'API key',
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            status,
            key: const ValueKey('api-key-status'),
            style: TextStyle(
              fontSize: 11,
              color: _clearApiKey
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
                  key: const ValueKey('setting-apiKey'),
                  controller: _text['apiKey'],
                  obscureText: !_showApiKey,
                  enableSuggestions: false,
                  autocorrect: false,
                  style: const TextStyle(color: DiveColors.text, fontSize: 12),
                  cursorColor: DiveColors.accent,
                  decoration: _inputDecoration(configured
                      ? '•••••••• saved securely — enter a new key to replace'
                      : 'Paste your API key'),
                ),
              ),
              const SizedBox(width: 6),
              SmallButton(
                key: const ValueKey('toggle-api-key'),
                label: _showApiKey ? 'Hide' : 'Show',
                onPressed: () => setState(() => _showApiKey = !_showApiKey),
              ),
              if (configured && !_clearApiKey) ...[
                const SizedBox(width: 6),
                SmallButton(
                  key: const ValueKey('clear-api-key'),
                  label: 'Remove',
                  onPressed: () => setState(() {
                    _clearApiKey = true;
                    _text['apiKey']!.clear();
                  }),
                ),
              ],
            ],
          ),
        ],
      ),
      hint: 'Encrypted with OS secure storage on this device. Never written to settings.json, '
          'logs, or shown again.',
    );
  }

  Widget _linkRow(String label, String text, String url, {bool monospace = false}) => Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          MetaLabel(label),
          const SizedBox(height: 3),
          HoverBox(
            onTap: widget.openExternal == null ? null : () => unawaited(widget.openExternal!(url)),
            builder: (hovered) => Text(
              text,
              style: (monospace ? mono(size: 11) : const TextStyle(fontSize: 12)).copyWith(
                color: DiveColors.accent,
                decoration: hovered ? TextDecoration.underline : TextDecoration.none,
                decorationColor: DiveColors.accent,
              ),
            ),
          ),
        ],
      );

  Widget _textField(
    String field,
    String label, {
    String? placeholder,
    String? hint,
    bool numeric = false,
  }) {
    final control = TextField(
      key: ValueKey('setting-$field'),
      controller: _text[field],
      keyboardType: numeric ? TextInputType.number : TextInputType.text,
      style: const TextStyle(color: DiveColors.text, fontSize: 12),
      cursorColor: DiveColors.accent,
      decoration: _inputDecoration(placeholder),
    );
    return _labeled(field, label, control, hint: hint);
  }

  Widget _select(
    String field,
    String label,
    List<String> options,
    Map<String, String> labels,
    ValueChanged<String> onChanged, {
    Set<String> disabled = const {},
    String? placeholder,
  }) {
    final value = '${_value(field)}';
    return _labeled(
      field,
      label,
      DropdownButtonFormField<String>(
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
        decoration: _inputDecoration(null),
        items: [
          for (final option in options)
            DropdownMenuItem(
              value: option,
              enabled: !disabled.contains(option),
              child: Text(
                labels[option] ?? option,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: disabled.contains(option) ? DiveColors.dim : DiveColors.text,
                  fontSize: 12,
                ),
              ),
            ),
        ],
        onChanged: (selected) {
          if (selected != null) onChanged(selected);
        },
      ),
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
      opacity: 1,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Opacity(
            opacity: enabled ? 1 : 0.6,
            child: HoverBox(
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
          ),
        ],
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

  Widget _summary(List<(String, String, bool)> items, {bool wideLast = false}) =>
      LayoutBuilder(builder: (context, constraints) {
        final width = (constraints.maxWidth - 16) / 2;
        return Wrap(
          spacing: 16,
          runSpacing: 10,
          children: [
            for (var i = 0; i < items.length; i++)
              SizedBox(
                width: wideLast && i == items.length - 1 ? constraints.maxWidth : width,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    MetaLabel(items[i].$1),
                    const SizedBox(height: 3),
                    SelectableText(
                      items[i].$2,
                      style: items[i].$3
                          ? mono(size: 11, color: DiveColors.body)
                          : TextStyle(
                              fontSize: 12,
                              color: items[i].$2 == 'available' ? DiveColors.green : DiveColors.body,
                            ),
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
