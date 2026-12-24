import 'dart:io' show File;

import 'package:material_ui/material_ui.dart';

import '../i18n/i18n.dart';
import '../models.dart';
import 'popup_common.dart';

// Port of the coding handoff card in desktop/src/renderer/BarApp.tsx and bar.css
// (`orb-harness-choice`): what the user said, the prompt that would go to the
// coding agent, the window it was asked from, and where to send it. Nothing is
// sent before the user confirms.

const _text = Color(0xFFE6EDF7);
const _muted = Color(0xFF8EA2C0);
const _panelBorder = Color(0xFF223352);
const _softBorder = Color(0xDB223352);
const _blue = Color(0xFF7DD3FC);
const _accent = Color(0xFF5EEAD4);
const _danger = Color(0xFFFCA5A5);
const _controlFill = Color(0xDB121E34);
const _mono = ['Cascadia Mono', 'monospace'];

/// `workspace · agent` above the orb while a coding session is bound.
class HarnessChip extends StatelessWidget {
  const HarnessChip({super.key, required this.label});

  final String label;

  @override
  Widget build(BuildContext context) => Container(
        key: const ValueKey('harness-chip'),
        constraints: const BoxConstraints(maxWidth: 288),
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 3),
        decoration: BoxDecoration(
          color: const Color(0xDB0B1322),
          border: Border.all(color: _panelBorder),
          borderRadius: BorderRadius.circular(999),
        ),
        child: Text(
          label,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: const TextStyle(fontSize: 10.5, height: 1.3, color: _muted),
        ),
      );
}

class HandoffCard extends StatelessWidget {
  const HandoffCard({
    super.key,
    required this.choice,
    required this.prompt,
    required this.workspaceId,
    required this.harnessId,
    required this.busy,
    required this.maxHeight,
    required this.onWorkspace,
    required this.onHarness,
    required this.onCancel,
    required this.onChooseFolder,
    required this.onConfirm,
    this.error,
  });

  static const cardWidth = 442.0;
  static const maxCardHeight = 670.0;
  static const _maxElements = 8;

  final HarnessChoice choice;
  final TextEditingController prompt;
  final String workspaceId;
  final String harnessId;
  final bool busy;
  final String? error;
  final double maxHeight;
  final ValueChanged<String> onWorkspace;
  final ValueChanged<String> onHarness;
  final VoidCallback onCancel;
  final VoidCallback onChooseFolder;
  final VoidCallback onConfirm;

  @override
  Widget build(BuildContext context) {
    final t = context.t;
    String labelOf(List<HarnessTarget> targets, String id) =>
        targets.where((target) => target.id == id).firstOrNull?.label ?? '';
    final harnesses = choice.availableHarnesses;
    final harnessLabel = labelOf(harnesses, harnessId);
    final target = [harnessLabel, labelOf(choice.workspaces, workspaceId)].where((s) => s.isNotEmpty).join(' · ');
    final agent = harnessLabel.isEmpty ? t('bar.harness.agentFallback') : harnessLabel;
    final promptLabel = t('bar.harness.finalPrompt', {'harness': agent});
    return Semantics(
      container: true,
      liveRegion: true,
      label: t('bar.harness.choiceAria'),
      child: Container(
        key: const ValueKey('handoff-card'),
        width: cardWidth,
        constraints: BoxConstraints(maxHeight: maxHeight),
        padding: const EdgeInsets.fromLTRB(16, 13, 16, 12),
        decoration: BoxDecoration(
          gradient: const LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: [Color(0xFC121E34), Color(0xFC09111F)],
          ),
          border: Border.all(color: const Color(0x61FBBF24)),
          borderRadius: BorderRadius.circular(17),
          boxShadow: const [
            BoxShadow(color: Color(0x80000000), blurRadius: 48, offset: Offset(0, 18)),
            BoxShadow(color: Color(0x4D000000), blurRadius: 10, offset: Offset(0, 2)),
          ],
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            _header(t, target),
            Flexible(
              child: SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    if (choice.originalText.isNotEmpty) ...[
                      const SizedBox(height: 9),
                      _Label(t('bar.harness.youSaid')),
                      _quote(choice.originalText),
                    ],
                    const SizedBox(height: 9),
                    Row(
                      children: [
                        Expanded(child: _Label(promptLabel)),
                        const SizedBox(width: 8),
                        Text(t('bar.harness.promptEditable'), style: const TextStyle(fontSize: 8.5, color: _blue)),
                      ],
                    ),
                    const SizedBox(height: 5),
                    _promptField(promptLabel),
                    const SizedBox(height: 9),
                    _Label(t('bar.harness.visualContext')),
                    ..._visualContext(t),
                    const SizedBox(height: 9),
                    _Label(t('bar.harness.target')),
                    const SizedBox(height: 5),
                    if (choice.workspaces.isEmpty)
                      _Hint(t('bar.harness.noFolder'))
                    else ...[
                      _Label(t('bar.harness.project')),
                      const SizedBox(height: 5),
                      _options('workspace', choice.workspaces, workspaceId, onWorkspace),
                    ],
                    if (harnesses.isNotEmpty) ...[
                      const SizedBox(height: 7),
                      _Label(t('bar.harness.harness')),
                      const SizedBox(height: 5),
                      _options('harness', harnesses, harnessId, onHarness),
                    ],
                  ],
                ),
              ),
            ),
            const SizedBox(height: 9),
            _voiceRow(t),
            if (error case final message?) ...[
              const SizedBox(height: 8),
              Text(
                message,
                key: const ValueKey('handoff-error'),
                maxLines: 3,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(fontSize: 11, height: 1.4, color: _danger),
              ),
            ],
            const SizedBox(height: 10),
            _actions(t),
          ],
        ),
      ),
    );
  }

  Widget _header(Translator t, String target) {
    final needsFolder = choice.needsFolder;
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          width: 26,
          height: 26,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            gradient: const LinearGradient(
              begin: Alignment.topCenter,
              end: Alignment.bottomCenter,
              colors: [Color(0xFFFDE68A), Color(0xFFF59E0B)],
            ),
            borderRadius: BorderRadius.circular(9),
          ),
          child: const Text(
            '!',
            style: TextStyle(color: Color(0xFF2A1A03), fontSize: 13, fontWeight: FontWeight.w800, height: 1),
          ),
        ),
        const SizedBox(width: 9),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                t(needsFolder ? 'bar.harness.chooseFolder' : 'bar.harness.confirmTitle'),
                style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: Color(0xFFF7FBFF)),
              ),
              const SizedBox(height: 2),
              _Hint(
                choice.question.isNotEmpty
                    ? choice.question
                    : t(needsFolder ? 'bar.harness.noFolder' : 'bar.harness.confirmSub'),
              ),
            ],
          ),
        ),
        if (target.isNotEmpty) ...[
          const SizedBox(width: 9),
          Container(
            constraints: const BoxConstraints(maxWidth: 168),
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
            decoration: BoxDecoration(
              color: const Color(0x147DD3FC),
              border: Border.all(color: const Color(0x3D7DD3FC)),
              borderRadius: BorderRadius.circular(7),
            ),
            child: Text(
              '→ $target',
              key: const ValueKey('handoff-target'),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(
                fontSize: 9,
                color: Color(0xFFBAE6FD),
                fontFamily: 'Consolas',
                fontFamilyFallback: _mono,
              ),
            ),
          ),
        ],
      ],
    );
  }

  Widget _quote(String text) => Container(
        margin: const EdgeInsets.only(top: 5),
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
        decoration: const BoxDecoration(
          color: Color(0x0B5EEAD4),
          border: Border(left: BorderSide(color: Color(0x9E5EEAD4), width: 2)),
        ),
        child: Text('“$text”', style: const TextStyle(fontSize: 11.5, height: 1.5, color: Color(0xFFD8E9F8))),
      );

  Widget _promptField(String label) => Semantics(
        label: label,
        child: TextField(
          key: const ValueKey('handoff-prompt'),
          controller: prompt,
          enabled: !busy,
          minLines: 4,
          maxLines: 9,
          autocorrect: false,
          enableSuggestions: false,
          cursorColor: _accent,
          style: const TextStyle(
            fontSize: 10.5,
            height: 1.58,
            color: Color(0xFFC5D5E9),
            fontFamily: 'Consolas',
            fontFamilyFallback: _mono,
          ),
          decoration: InputDecoration(
            isDense: true,
            filled: true,
            fillColor: const Color(0xC7070D19),
            contentPadding: const EdgeInsets.symmetric(horizontal: 11, vertical: 10),
            enabledBorder: _border(_softBorder),
            disabledBorder: _border(_softBorder),
            focusedBorder: _border(const Color(0x6B5EEAD4)),
          ),
        ),
      );

  static OutlineInputBorder _border(Color color) =>
      OutlineInputBorder(borderRadius: BorderRadius.circular(10), borderSide: BorderSide(color: color));

  List<Widget> _visualContext(Translator t) {
    final visual = choice.visualContext;
    if (visual.isEmpty) return [const SizedBox(height: 5), _Hint(t('bar.harness.noVisualContext'))];
    return [
      if (visual.framePath.isNotEmpty)
        Padding(
          padding: const EdgeInsets.only(top: 5),
          child: ClipRRect(
            borderRadius: BorderRadius.circular(9),
            child: Image.file(
              File(visual.framePath),
              key: const ValueKey('handoff-frame'),
              height: 92,
              // The card is small: do not keep a full-size screenshot decoded.
              cacheWidth: (cardWidth * 2).round(),
              fit: BoxFit.cover,
              alignment: Alignment.topCenter,
              semanticLabel: t('bar.harness.screenshotAlt'),
              errorBuilder: (_, _, _) => const SizedBox.shrink(),
            ),
          ),
        ),
      const SizedBox(height: 6),
      Wrap(
        spacing: 5,
        runSpacing: 5,
        children: [
          if (visual.windowLabel.isNotEmpty) _chip('▣', visual.windowLabel),
          for (final element in visual.elements.take(_maxElements))
            if (element.name.isNotEmpty || element.role.isNotEmpty)
              _chip('◈', element.name.isNotEmpty ? element.name : element.role),
        ],
      ),
    ];
  }

  Widget _chip(String icon, String label) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 5),
        decoration: BoxDecoration(
          color: const Color(0xAD121E34),
          border: Border.all(color: _softBorder),
          borderRadius: BorderRadius.circular(7),
        ),
        child: Text.rich(
          TextSpan(children: [
            TextSpan(text: '$icon ', style: const TextStyle(color: _blue)),
            TextSpan(text: label),
          ]),
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: const TextStyle(fontSize: 9.5, color: Color(0xFFB7C8DE)),
        ),
      );

  Widget _options(String kind, List<HarnessTarget> targets, String selected, ValueChanged<String> onSelect) => Wrap(
        spacing: 5,
        runSpacing: 5,
        children: [
          for (final target in targets)
            _CardButton(
              key: ValueKey('handoff-$kind-${target.id}'),
              label: target.label,
              selected: target.id == selected,
              onPressed: busy ? null : () => onSelect(target.id),
            ),
        ],
      );

  Widget _voiceRow(Translator t) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
        decoration: BoxDecoration(
          color: const Color(0x0E5EEAD4),
          border: Border.all(color: const Color(0x3D5EEAD4)),
          borderRadius: BorderRadius.circular(10),
        ),
        child: Row(
          children: [
            const Icon(Icons.mic_none_rounded, size: 16, color: Color(0xFF99F6E4)),
            const SizedBox(width: 9),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    t('bar.harness.voiceWaiting'),
                    style: const TextStyle(fontSize: 10.5, fontWeight: FontWeight.w600, color: Color(0xFFD8F8F2)),
                  ),
                  Text(
                    t('bar.harness.voiceHint'),
                    style: const TextStyle(fontSize: 9, height: 1.35, color: _muted),
                  ),
                ],
              ),
            ),
          ],
        ),
      );

  Widget _actions(Translator t) => Wrap(
        alignment: WrapAlignment.end,
        spacing: 6,
        runSpacing: 6,
        children: [
          _CardButton(
            key: const ValueKey('handoff-cancel'),
            label: t('bar.harness.cancel'),
            onPressed: busy ? null : onCancel,
          ),
          _CardButton(
            key: const ValueKey('handoff-folder'),
            label: t('bar.harness.chooseFolderButton'),
            onPressed: busy ? null : onChooseFolder,
          ),
          ValueListenableBuilder(
            valueListenable: prompt,
            builder: (context, value, _) {
              final ready = !busy && workspaceId.isNotEmpty && harnessId.isNotEmpty && value.text.trim().isNotEmpty;
              return _CardButton(
                key: const ValueKey('handoff-confirm'),
                label: t(busy ? 'bar.harness.sending' : 'bar.harness.confirmSend'),
                primary: true,
                onPressed: ready ? onConfirm : null,
              );
            },
          ),
        ],
      );
}

class _Label extends StatelessWidget {
  const _Label(this.text);

  final String text;

  @override
  Widget build(BuildContext context) => Text(
        text.toUpperCase(),
        style: const TextStyle(fontSize: 9, fontWeight: FontWeight.w700, letterSpacing: 0.6, color: _muted),
      );
}

class _Hint extends StatelessWidget {
  const _Hint(this.text);

  final String text;

  @override
  Widget build(BuildContext context) =>
      Text(text, style: const TextStyle(fontSize: 10, height: 1.4, color: _muted));
}

class _CardButton extends StatelessWidget {
  const _CardButton({super.key, required this.label, required this.onPressed, this.selected, this.primary = false});

  final String label;
  final VoidCallback? onPressed;

  /// Null for a plain button; an option reports whether it is chosen.
  final bool? selected;
  final bool primary;

  @override
  Widget build(BuildContext context) {
    final chosen = selected ?? false;
    final button = TextButton(
      onPressed: onPressed,
      style: ButtonStyle(
        minimumSize: const WidgetStatePropertyAll(Size.zero),
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
        padding: WidgetStatePropertyAll(EdgeInsets.symmetric(horizontal: primary ? 12 : 9, vertical: 8)),
        backgroundColor: WidgetStatePropertyAll(
          primary ? const Color(0xFF0F766E) : (chosen ? const Color(0x262DD4BF) : _controlFill),
        ),
        foregroundColor: WidgetStatePropertyAll(primary || chosen ? const Color(0xFFF0FDFA) : _text),
        textStyle: WidgetStatePropertyAll(
          // A button's text style replaces the Bar's, font fallback included.
          TextStyle(
            fontSize: 11.5,
            height: 1.2,
            fontWeight: primary ? FontWeight.w600 : FontWeight.w400,
            fontFamilyFallback: popupFontFallback,
          ),
        ),
        shape: WidgetStatePropertyAll(RoundedRectangleBorder(borderRadius: BorderRadius.circular(8))),
        side: WidgetStateProperty.resolveWith((states) {
          final active = states.contains(WidgetState.hovered) || states.contains(WidgetState.focused);
          final color = primary ? const Color(0xB85EEAD4) : (chosen || active ? _accent : _panelBorder);
          return BorderSide(color: color);
        }),
      ),
      child: Text(label, maxLines: 1, overflow: TextOverflow.ellipsis),
    );
    return Semantics(
      selected: selected,
      child: Opacity(opacity: onPressed == null ? 0.45 : 1, child: button),
    );
  }
}
