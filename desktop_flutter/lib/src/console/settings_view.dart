import 'dart:async';
import 'dart:math' as math;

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

/// Link the About card may open (same allowlist as the Electron shell's
/// OPEN_EXTERNAL handler).
const repositoryUrl = 'https://github.com/icodehq/icode-dive';
const releaseLabel = 'v0.3.1';

String platformLabel(String platform) => switch (platform) {
      'win32' => 'Windows',
      'darwin' => 'macOS',
      'linux' => 'Linux',
      _ => platform,
    };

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
    this.platform = 'win32',
  });

  final SettingsSnapshot snapshot;
  final SettingsGroup activeGroup;
  final String dataDir;
  final bool sidecarAlive;

  /// A realtime session is active; saving waits until it ends.
  final bool running;
  final ConfigView? config;
  final ValueChanged<List<SettingsGroup>> onDirtyGroupsChange;
  final SaveSettings onSave;
  final VoidCallback onSaved;
  final Future<List<LiveProviderInfo>> Function() listLiveProviders;
  final Future<void> Function() openDataFolder;

  /// Re-runs the setup guide.
  final VoidCallback? openOnboarding;
  final Future<void> Function(String url)? openExternal;

  /// `process.platform`-style id for the Desktop group.
  final String platform;

  @override
  State<SettingsView> createState() => SettingsViewState();
}

@visibleForTesting
class SettingsViewState extends State<SettingsView> {
  late AppSettings _form;
  final _apiKey = TextEditingController();
  final _workspace = TextEditingController();
  bool _saving = false;
  String _stage = 'idle';
  String? _saveMessage;
  String? _error;
  String? _folderError;
  bool _showApiKey = false;
  bool _clearApiKey = false;
  bool _advancedOpen = false;
  List<LiveProviderInfo> _providers = const [];
  String? _providersError;
  int _providersRequest = 0;
  List<SettingsGroup> _reportedDirty = const [];

  @override
  void initState() {
    super.initState();
    _apiKey.addListener(_onApiKey);
    _workspace.addListener(_onWorkspace);
    _reset(widget.snapshot.settings);
    if (widget.sidecarAlive) unawaited(_loadProviders());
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
    _apiKey.dispose();
    _workspace.dispose();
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
      });
    } on Object catch (err) {
      if (!mounted || request != _providersRequest) return;
      setState(() => _providersError = '$err');
    }
  }

  void _reset(AppSettings settings) {
    _form = settings;
    _showApiKey = false;
    _clearApiKey = false;
    _setText(_apiKey, _onApiKey, '');
    _setText(_workspace, _onWorkspace, settings.liveWorkspaceId);
  }

  static void _setText(TextEditingController controller, VoidCallback listener, String text) {
    controller.removeListener(listener);
    controller.value = TextEditingValue(
      text: text,
      selection: TextSelection.collapsed(offset: text.length),
    );
    controller.addListener(listener);
  }

  String get _apiKeyInput => _apiKey.text.trim();

  bool get _secretDirty => _apiKeyInput.isNotEmpty || _clearApiKey;

  void _onApiKey() => setState(() {
        if (_apiKey.text.isNotEmpty) _clearApiKey = false;
      });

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
      final key = _apiKeyInput;
      final secret = _clearApiKey
          ? const SecretUpdate.remove()
          : key.isNotEmpty
              ? SecretUpdate.replace(key)
              : null;
      await widget.onSave(_form, secret, (stage, [message]) {
        if (!mounted || !_saving) return;
        setState(() {
          _stage = stage;
          if (stage == 'error') {
            _saveMessage = message;
            _error = message ?? 'Failed to save settings';
          }
        });
      });
      if (!mounted) return;
      setState(() {
        _setText(_apiKey, _onApiKey, '');
        _showApiKey = false;
        _clearApiKey = false;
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
    final group = widget.activeGroup;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Expanded(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(24, 20, 24, 24),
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
              const SizedBox(height: 14),
              if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 14)],
              Align(
                alignment: Alignment.topLeft,
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 780),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: _gap(_cards(group), 14),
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

  List<Widget> _cards(SettingsGroup group) {
    final snapshot = widget.snapshot;
    switch (group) {
      case SettingsGroup.model:
        return [_modelCard()];
      case SettingsGroup.approval:
        return [
          _Card('Side-effect policy', [
            _select('policy', 'Policy mode', const ['review', 'auto', 'dry-run'], const {
              'review': 'Review — ask before side effects',
              'auto': 'Auto — run routine actions',
              'dry-run': 'Dry-run — plan without acting',
            }, (v) => _update(_form.copyWith(policy: v))),
            const _Hint(
              'Every tool call from the realtime model goes through this policy, the approval '
              'card/Confirm Pill, action limits and the local journal.',
            ),
          ]),
        ];
      case SettingsGroup.desktop:
        return [
          _Card('Runtime', [
            _summary([
              ('Platform', platformLabel(widget.platform), false),
              ('Desktop bridge', widget.config?.bridge ?? 'auto', false),
              ('Capture source', 'Active window (foreground)', false),
              ('Policy', widget.config?.policy ?? _form.policy, false),
            ]),
          ]),
        ];
      case SettingsGroup.privacy:
        final dataDir = widget.dataDir.isNotEmpty ? widget.dataDir : (snapshot.dataDir ?? '—');
        return [
          _Card('Screen capture protection', [
            _toggle(
              'contentProtection',
              'Exclude iCode Dive windows from screen capture',
              'Keeps Dive Bar, Console, Dive Overlay and Confirm Pill out of model screenshots and '
                  'screen-sharing tools.',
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
              child: SelectableText(dataDir, style: mono(size: 10.5, color: DiveColors.header)),
            ),
            Align(
              alignment: Alignment.centerLeft,
              child: SmallButton(
                key: const ValueKey('open-data-folder'),
                label: 'Open data folder',
                onPressed: () => unawaited(_openFolder()),
              ),
            ),
            if (_folderError != null) ErrorBanner(_folderError!),
            const _Hint(
              'Session metadata, journals and frames stay on this machine. Clear history from the '
              'Tasks sidebar when you want to remove saved sessions.',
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
            _linkRow(
              'Repository',
              'icodehq/icode-dive',
              repositoryUrl,
              key: const ValueKey('open-repository'),
              monospace: true,
            ),
            const _Hint(
              'Realtime-only computer-use harness: one realtime model handles audio, screen frames '
              'and tools; the sidecar keeps policy, approvals and local history.',
            ),
            Align(
              alignment: Alignment.centerLeft,
              child: SmallButton(
                key: const ValueKey('open-onboarding'),
                label: 'Open setup guide',
                onPressed: widget.running ? null : widget.openOnboarding,
              ),
            ),
          ]),
        ];
    }
  }

  // ---------------------------------------------------------------- Model group

  Widget _modelCard() {
    final snapshot = widget.snapshot;
    final form = _form;
    LiveProviderInfo? selected;
    for (final provider in _providers) {
      if (provider.id == form.liveProvider) selected = provider;
    }
    final isQwen = form.liveProvider == 'qwen';
    final isMock = form.liveProvider == 'mock';
    final ordered = [..._providers]..sort((a, b) => (a.id == 'mock' ? 1 : 0) - (b.id == 'mock' ? 1 : 0));
    final keyInput = _apiKeyInput;
    final keyReady = isMock ||
        (snapshot.liveApiKeyConfigured && !_clearApiKey) ||
        (keyInput.isNotEmpty && !_clearApiKey);
    final workspaceReady = !isQwen || form.liveWorkspaceId.trim().isNotEmpty;
    final savedJson = snapshot.settings.toJson();
    final formJson = form.toJson();
    final liveDirty = liveSettingFields.any((field) => formJson[field] != savedJson[field]) ||
        keyInput.isNotEmpty ||
        _clearApiKey;
    final tone = form.liveProvider.isEmpty
        ? 'idle'
        : !keyReady || !workspaceReady
            ? 'warn'
            : liveDirty
                ? 'warn'
                : 'ready';
    const almostDone = 'Almost done — click Save changes at the bottom to apply this setup.';
    const ready = 'Ready. Open the Dive Bar and press the mic.';
    final statusText = form.liveProvider.isEmpty
        ? 'Choose a provider to get started.'
        : isMock
            ? (liveDirty ? almostDone : ready)
            : !keyReady
                ? 'Paste your API key below to continue.'
                : !workspaceReady
                    ? 'Add your Workspace ID from Bailian — it starts with ws-.'
                    : liveDirty
                        ? almostDone
                        : ready;

    return _Card('Realtime model', [
      const _Hint(
        'One realtime model drives everything: audio, optional active-window frames and '
        'policy-gated tool calls. There is no separate whisper or text-planning model.',
      ),
      if (_providersError != null) ErrorBanner(_providersError!),
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const Text(
            '1. Choose a provider',
            style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: DiveColors.header),
          ),
          const SizedBox(height: 8),
          _providerGrid([
            for (final provider in ordered)
              _ProviderCard(
                key: ValueKey('setting-liveProvider-${provider.id}'),
                name: provider.name,
                meta: liveProviderSummary(provider.id),
                selected: form.liveProvider == provider.id,
                onTap: () => _selectProvider(provider.id),
              ),
            if (form.liveProvider.isNotEmpty && selected == null)
              _ProviderCard(
                key: const ValueKey('live-provider-unknown'),
                name: form.liveProvider,
                meta: 'Saved provider (unavailable)',
                selected: true,
                unknown: true,
                trailing: SmallButton(
                  key: const ValueKey('clear-live-provider'),
                  label: 'Clear',
                  onPressed: () => _selectProvider(''),
                ),
              ),
          ]),
          if (_providers.isEmpty && widget.sidecarAlive && _providersError == null) ...[
            const SizedBox(height: 8),
            const _Hint('Loading providers…'),
          ],
        ],
      ),
      if (selected != null) ...[
        _setupGuide(selected, isQwen: isQwen, isMock: isMock),
        if (isMock)
          const _Hint(
            'No credentials are needed for Mock Live. Select Qwen, Gemini or Claude when you are ready to '
            'connect a real model.',
          )
        else
          _apiKeyField(),
        if (isQwen)
          _labeled(
            'Workspace ID',
            TextField(
              key: const ValueKey('setting-liveWorkspaceId'),
              controller: _workspace,
              enableSuggestions: false,
              autocorrect: false,
              style: const TextStyle(color: DiveColors.text, fontSize: 12),
              cursorColor: DiveColors.accent,
              decoration: _inputDecoration('ws-xxxxxxxx'),
            ),
            hint: 'Starts with ws-. Copy it from Bailian; you can also paste the workspace URL.',
          ),
        _Readiness(key: const ValueKey('live-readiness'), tone: tone, text: statusText),
        _advanced(selected, isQwen: isQwen),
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
                'Speak replies aloud',
                "Streams the model's voice answer through your speakers. Use headphones if you hear echo.",
                (v) => _update(_form.copyWith(liveSpeakReplies: v)),
                disabled: !selected.capabilities.audioOut,
              ),
              const SizedBox(height: 10),
              _toggle(
                'liveVideoEnabled',
                'Let the model see my screen',
                'Sends the active window at about 1 FPS while a session is running. Frames are not '
                    'written to disk.',
                (v) => _update(_form.copyWith(liveVideoEnabled: v)),
                disabled: selected.capabilities.videoMode == 'none',
              ),
            ],
          ),
        ),
      ],
    ]);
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

  Widget _setupGuide(LiveProviderInfo provider, {required bool isQwen, required bool isMock}) {
    final List<List<InlineSpan>> steps;
    if (isMock) {
      steps = const [
        [TextSpan(text: 'Built-in offline provider for development and smoke tests.')],
        [
          TextSpan(
            text: 'No API key, workspace or network needed — just press the mic or type in the Dive Bar.',
          ),
        ],
      ];
    } else if (isQwen) {
      steps = [
        const [
          TextSpan(text: 'Open the Bailian console, go to '),
          TextSpan(text: 'API Key', style: _strong),
          TextSpan(text: ', and copy a key.'),
        ],
        [
          const TextSpan(text: 'Copy your '),
          const TextSpan(text: 'Workspace ID', style: _strong),
          const TextSpan(text: ' — it starts with '),
          TextSpan(text: 'ws-', style: mono(size: 11, color: DiveColors.monoText)),
          const TextSpan(text: ' and appears in the console URL or workspace selector.'),
        ],
        const [
          TextSpan(text: 'Paste both below. Region stays '),
          TextSpan(text: 'Beijing', style: _strong),
          TextSpan(text: ' unless your workspace is in Singapore (change it under Advanced).'),
        ],
      ];
    } else if (provider.id == 'claude') {
      steps = const [
        [TextSpan(text: 'Open the Claude Console, create an API key, and copy it. Paste it below.')],
        [
          TextSpan(text: 'Claude is '),
          TextSpan(text: 'turn-based', style: _strong),
          TextSpan(text: ': it sees a screenshot with each turn and replies in text (no spoken replies).'),
        ],
        [
          TextSpan(text: 'For voice input, set '),
          TextSpan(text: 'ICODE_DIVE_WHISPER_BIN', style: _strong),
          TextSpan(text: ' and '),
          TextSpan(text: 'ICODE_DIVE_WHISPER_MODEL', style: _strong),
          TextSpan(text: ' to a local whisper.cpp; otherwise type in the Dive Bar.'),
        ],
      ];
    } else {
      steps = const [
        [TextSpan(text: 'Open Google AI Studio, create an API key, and copy it.')],
        [TextSpan(text: 'Paste it below. No workspace ID or region is needed.')],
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
                'How to connect ${provider.name}',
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
                      'Open console ↗',
                      _external(provider.consoleUrl),
                      key: const ValueKey('open-live-console'),
                    ),
                  if ((provider.docsUrl ?? '').isNotEmpty)
                    _linkButton(
                      'Setup docs ↗',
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

  Widget _advanced(LiveProviderInfo provider, {required bool isQwen}) {
    final models = provider.models;
    final model = _form.liveModel;
    final modelOptions = <String>[
      if (models.isEmpty) model,
      if (model.isNotEmpty && models.isNotEmpty && !models.any((m) => m.id == model)) model,
      for (final m in models) m.id,
    ];
    final modelLabels = <String, String>{
      if (models.isEmpty) model: model.isEmpty ? 'Select a provider first' : model,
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
                    'Advanced options — model${isQwen ? ' & region' : ''}',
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
                'Model',
                modelOptions,
                modelLabels,
                (v) => _update(_form.copyWith(liveModel: v)),
                enabled: models.isNotEmpty,
              ),
              if (isQwen)
                _select('liveRegion', 'Region', const ['cn-beijing', 'cn-singapore'], const {
                  'cn-beijing': 'Beijing (cn-beijing)',
                  'cn-singapore': 'Singapore (cn-singapore)',
                }, (v) => _update(_form.copyWith(liveRegion: v))),
            ]),
          ],
        ],
      ),
    );
  }

  Widget _apiKeyField() {
    final configured = widget.snapshot.liveApiKeyConfigured;
    final status = _clearApiKey
        ? 'Saved key will be removed when you save.'
        : _apiKeyInput.isNotEmpty
            ? 'New key — click Save changes to store it.'
            : configured
                ? 'Saved securely'
                : 'Not configured yet';
    return _labeled(
      'API key',
      Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            status,
            key: const ValueKey('live-api-key-status'),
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
                  key: const ValueKey('setting-liveApiKey'),
                  controller: _apiKey,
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
                key: const ValueKey('toggle-live-api-key'),
                label: _showApiKey ? 'Hide' : 'Show',
                onPressed: () => setState(() => _showApiKey = !_showApiKey),
              ),
              if (configured && !_clearApiKey) ...[
                const SizedBox(width: 6),
                SmallButton(
                  key: const ValueKey('clear-live-api-key'),
                  label: 'Remove',
                  onPressed: () => setState(() {
                    _setText(_apiKey, _onApiKey, '');
                    _clearApiKey = true;
                  }),
                ),
              ],
            ],
          ),
        ],
      ),
      hint: 'Encrypted and stored on this device. Only sent to the selected provider during a session.',
    );
  }

  // ------------------------------------------------------------------ Save bar

  Widget _saveBar(bool dirty) {
    var status = 'Changes are saved. Saving restarts the sidecar.';
    if (widget.running) {
      status = 'Wait for the active realtime session to finish before saving.';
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
            label: 'Discard',
            onPressed: !dirty || _saving ? null : _discard,
          ),
          const SizedBox(width: 8),
          ConsoleButton(
            key: const ValueKey('save-settings'),
            label: _saving ? 'Saving…' : 'Save changes',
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
  }) {
    final value = '${_value(field)}';
    return _labeled(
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
