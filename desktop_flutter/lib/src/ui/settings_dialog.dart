import 'dart:io' show Platform;

import 'package:material_ui/material_ui.dart';

import '../app_controller.dart';
import '../models.dart';
import '../settings.dart';
import '../theme.dart';
import 'widgets.dart';

Future<void> showSettingsDialog(BuildContext context, AppController controller) {
  return showDialog<void>(
    context: context,
    barrierColor: const Color(0xB803070F),
    builder: (_) => SettingsDialog(controller: controller),
  );
}

/// Port of desktop/src/renderer/SettingsModal.tsx.
class SettingsDialog extends StatefulWidget {
  const SettingsDialog({super.key, required this.controller, this.pttSupported});

  final AppController controller;

  /// The global push-to-talk hook is Windows-only. Defaults to the platform.
  final bool? pttSupported;

  @override
  State<SettingsDialog> createState() => _SettingsDialogState();
}

class _SettingsDialogState extends State<SettingsDialog> {
  late final SettingsSnapshot _snapshot;
  late AppSettings _form;
  final _text = <String, TextEditingController>{};
  bool _saving = false;
  bool _checking = false;
  ModelCheckResult? _check;
  String? _error;

  AppController get _c => widget.controller;

  @override
  void initState() {
    super.initState();
    _snapshot = _c.settingsSnapshot;
    _form = _snapshot.settings;
    final values = {
      'baseUrl': _form.baseUrl,
      'model': _form.model,
      'apiKeyEnv': _form.apiKeyEnv,
      'anthropicVersion': _form.anthropicVersion,
      'maxTokens': '${_form.maxTokens}',
      'sttLanguage': _form.sttLanguage,
      'sttBaseUrl': _form.sttBaseUrl,
      'sttModel': _form.sttModel,
    };
    values.forEach((key, value) => _text[key] = TextEditingController(text: value));
  }

  @override
  void dispose() {
    for (final controller in _text.values) {
      controller.dispose();
    }
    super.dispose();
  }

  AppSettings _collect() {
    String t(String key) => _text[key]!.text.trim();
    return _form.copyWith(
      baseUrl: t('baseUrl'),
      model: t('model'),
      apiKeyEnv: t('apiKeyEnv'),
      anthropicVersion: t('anthropicVersion'),
      maxTokens: int.tryParse(t('maxTokens')) ?? 0,
      sttLanguage: t('sttLanguage'),
      sttBaseUrl: t('sttBaseUrl'),
      sttModel: t('sttModel'),
    );
  }

  Future<void> _checkModel() async {
    setState(() {
      _checking = true;
      _error = null;
    });
    try {
      final result = await _c.requireClient().checkModel();
      if (mounted) setState(() => _check = result);
    } on Object catch (err) {
      if (mounted) {
        setState(() {
          _check = null;
          _error = '$err';
        });
      }
    } finally {
      if (mounted) setState(() => _checking = false);
    }
  }

  Future<void> _save() async {
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await _c.saveSettings(_collect());
      if (mounted) Navigator.of(context).pop();
    } on Object catch (err) {
      if (mounted) setState(() => _error = '$err');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: _c,
      builder: (context, _) {
        final busy = _c.isRunning || _c.voiceBusy;
        final whisper = _snapshot.whisper;
        final pttSupported = widget.pttSupported ?? Platform.isWindows;
        return DiveDialog(
          title: 'Settings',
          subtitle: 'Saved to settings.json; secrets stay in environment variables',
          maxWidth: 760,
          actions: [
            SmallButton(
              label: 'Close',
              onPressed: _saving ? null : () => Navigator.of(context).pop(),
            ),
          ],
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(18, 16, 18, 18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (_snapshot.envOverrides.isNotEmpty) ...[
                  NoticeBanner(
                    child: Text.rich(TextSpan(children: [
                      const TextSpan(text: 'Environment overrides active: '),
                      TextSpan(
                        text: _snapshot.envOverrides.join(', '),
                        style: mono(color: const Color(0xFFBAE6FD)),
                      ),
                    ])),
                  ),
                  const SizedBox(height: 16),
                ],
                if (_error != null) ...[
                  ErrorBanner(_error!),
                  const SizedBox(height: 16),
                ],
                _Section(
                  title: 'Model',
                  children: [
                    _Grid(children: [
                      _choice('Protocol', _form.provider, modelProviders,
                          (v) => _form = _form.copyWith(provider: v)),
                      _field('Base URL', 'baseUrl', hint: 'https://api.deepseek.com/v1'),
                      _field('Model', 'model', hint: 'deepseek-flash'),
                      _field('API key env name', 'apiKeyEnv', hint: 'ICODE_DIVE_API_KEY'),
                      _choice('Auth scheme (Anthropic)', _form.authScheme, authSchemes,
                          (v) => _form = _form.copyWith(authScheme: v)),
                      _field('Anthropic version', 'anthropicVersion'),
                      _field('Max tokens', 'maxTokens', numeric: true),
                    ]),
                    Wrap(
                      spacing: 10,
                      runSpacing: 6,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        SmallButton(
                          label: _checking ? 'Checking…' : 'Check current model',
                          onPressed: _c.sidecarAlive && !_checking ? _checkModel : null,
                        ),
                        if (_check != null)
                          Tooltip(
                            message: _check!.detail ?? '',
                            child: Text(
                              _check!.label,
                              style: mono(
                                size: 10,
                                color: _check!.healthy ? DiveColors.green : DiveColors.red,
                              ),
                            ),
                          ),
                        const _Hint('Uses the currently running sidecar config'),
                      ],
                    ),
                  ],
                ),
                const SizedBox(height: 16),
                _Section(
                  title: 'Voice / Speech-to-text',
                  children: [
                    _Grid(children: [
                      _choice(
                        'STT provider',
                        _form.sttProvider,
                        sttProviders,
                        (v) => _form = _form.copyWith(sttProvider: v),
                        labels: {
                          'auto': 'auto (local whisper when available)',
                          if (whisper == null) 'local-whisper': 'local-whisper (not installed)',
                        },
                        disabled: {if (whisper == null) 'local-whisper'},
                      ),
                      _field('STT language', 'sttLanguage', hint: 'auto / zh / en'),
                      _field('STT base URL', 'sttBaseUrl', hint: 'http://127.0.0.1:8080/v1'),
                      _field('STT model', 'sttModel', hint: 'whisper-large-v3-turbo'),
                    ]),
                    _Hint(
                      whisper != null
                          ? 'Local whisper: available · ${whisper.model}'
                          : 'Local whisper: not installed (run sidecar/scripts/fetch-whisper.mjs)',
                    ),
                  ],
                ),
                const SizedBox(height: 16),
                _Section(
                  title: 'Behavior',
                  children: [
                    _Grid(children: [
                      _choice('Policy mode', _form.policy, const ['review', 'auto', 'dry-run'],
                          (v) => _form = _form.copyWith(policy: v)),
                    ]),
                    _checkRow(
                      'Automatically submit voice transcripts',
                      _form.autoSubmitVoice,
                      (v) => _form = _form.copyWith(autoSubmitVoice: v),
                    ),
                    _checkRow(
                      'Enable global push-to-talk${pttSupported ? '' : ' (Windows-only hook)'}',
                      _form.pttEnabled,
                      pttSupported ? (v) => _form = _form.copyWith(pttEnabled: v) : null,
                    ),
                  ],
                ),
                const SizedBox(height: 14),
                Container(
                  padding: const EdgeInsets.only(top: 14),
                  decoration: const BoxDecoration(
                    border: Border(top: BorderSide(color: Color(0xCC223352))),
                  ),
                  child: Row(
                    children: [
                      Expanded(
                        child: _Hint(
                          busy
                              ? 'Wait for the active task or voice session to finish before saving.'
                              : 'Saving restarts the sidecar.',
                        ),
                      ),
                      SmallButton(
                        label: 'Cancel',
                        onPressed: _saving ? null : () => Navigator.of(context).pop(),
                      ),
                      const SizedBox(width: 8),
                      DiveButton(
                        label: _saving ? 'Restarting…' : 'Save & restart sidecar',
                        kind: DiveButtonKind.primary,
                        enabled: !_saving && !busy,
                        onPressed: _save,
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  Widget _field(String label, String key, {String? hint, bool numeric = false}) {
    return _Labeled(
      label: label,
      child: TextField(
        controller: _text[key],
        keyboardType: numeric ? TextInputType.number : TextInputType.text,
        style: const TextStyle(color: DiveColors.text, fontSize: 12),
        decoration: _inputDecoration(hint),
      ),
    );
  }

  Widget _choice(
    String label,
    String value,
    List<String> options,
    void Function(String value) onChanged, {
    Map<String, String> labels = const {},
    Set<String> disabled = const {},
  }) {
    return _Labeled(
      label: label,
      child: DropdownButtonFormField<String>(
        initialValue: value,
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
          if (selected != null) setState(() => onChanged(selected));
        },
      ),
    );
  }

  Widget _checkRow(String label, bool value, void Function(bool value)? onChanged) {
    return Opacity(
      opacity: onChanged == null ? 0.5 : 1,
      child: InkWell(
        onTap: onChanged == null ? null : () => setState(() => onChanged(!value)),
        borderRadius: BorderRadius.circular(6),
        child: Row(
          children: [
            Checkbox(
              value: value,
              visualDensity: VisualDensity.compact,
              activeColor: DiveColors.accentStrong,
              checkColor: const Color(0xFF042F2E),
              side: const BorderSide(color: DiveColors.inputBorder, width: 1.5),
              onChanged: onChanged == null ? null : (v) => setState(() => onChanged(v ?? false)),
            ),
            Flexible(
              child: Text(label, style: const TextStyle(color: DiveColors.body, fontSize: 12)),
            ),
          ],
        ),
      ),
    );
  }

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
      contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 10),
      border: border(DiveColors.inputBorder),
      enabledBorder: border(DiveColors.inputBorder),
      focusedBorder: border(DiveColors.accentStrong),
    );
  }
}

class _Section extends StatelessWidget {
  const _Section({required this.title, required this.children});

  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      decoration: BoxDecoration(
        color: const Color(0x800B1425),
        border: Border.all(color: const Color(0xB3223352)),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            title.toUpperCase(),
            style: const TextStyle(
              color: DiveColors.header,
              fontSize: 11,
              fontWeight: FontWeight.w700,
              letterSpacing: 0.9,
            ),
          ),
          for (final child in children) ...[const SizedBox(height: 10), child],
        ],
      ),
    );
  }
}

/// Two-column form grid (`.settings-grid`).
class _Grid extends StatelessWidget {
  const _Grid({required this.children});

  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(builder: (context, constraints) {
      final width = (constraints.maxWidth - 14) / 2;
      return Wrap(
        spacing: 14,
        runSpacing: 10,
        children: [for (final child in children) SizedBox(width: width, child: child)],
      );
    });
  }
}

class _Labeled extends StatelessWidget {
  const _Labeled({required this.label, required this.child});

  final String label;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(label, style: const TextStyle(color: DiveColors.muted, fontSize: 11)),
        const SizedBox(height: 5),
        child,
      ],
    );
  }
}

class _Hint extends StatelessWidget {
  const _Hint(this.text);

  final String text;

  @override
  Widget build(BuildContext context) =>
      Text(text, style: const TextStyle(color: DiveColors.muted, fontSize: 11));
}
