import 'package:material_ui/material_ui.dart';

import 'i18n/i18n.dart';

/// Palette from desktop/src/renderer/styles.css.
abstract final class DiveColors {
  static const bg = Color(0xFF0B1220);
  static const panelBorder = Color(0xFF223352);
  static const text = Color(0xFFE6EDF7);
  static const muted = Color(0xFF8EA2C0);
  static const dim = Color(0xFF6F84A3);
  static const accent = Color(0xFF5EEAD4);
  static const accentStrong = Color(0xFF2DD4BF);
  static const amber = Color(0xFFFBBF24);
  static const red = Color(0xFFF87171);
  static const green = Color(0xFF34D399);
  static const body = Color(0xFFD7E3F4);
  static const monoText = Color(0xFFA9C4E8);
  static const value = Color(0xFFCFE0F7);
  static const header = Color(0xFFB9C9E0);
  static const eventType = Color(0xFF8FB4E8);
  static const inputBorder = Color(0xFF2C4166);
  static const inputBg = Color(0xFF0B1425);
  static const frameBg = Color(0xFF08101E);
  static const scrollbar = Color(0xFF26395D);
  static const pillBg = Color(0xCC121E34);
}

const monoFamily = 'Consolas';
// Chinese faces after the monospace ones, like --mono in styles.css.
const monoFallback = ['Cascadia Mono', 'Menlo', 'DejaVu Sans Mono', ...cjkFontFallback, 'monospace'];

TextStyle mono({double size = 11, Color color = DiveColors.monoText, FontWeight? weight}) =>
    TextStyle(
      fontFamily: monoFamily,
      fontFamilyFallback: monoFallback,
      fontSize: size,
      color: color,
      fontWeight: weight,
    );

ThemeData buildDiveTheme() {
  final base = ThemeData(
    brightness: Brightness.dark,
    colorScheme: const ColorScheme.dark(
      primary: DiveColors.accentStrong,
      secondary: DiveColors.accent,
      surface: DiveColors.bg,
      error: DiveColors.red,
    ),
    scaffoldBackgroundColor: DiveColors.bg,
  );
  return base.copyWith(
    // The CJK faces keep Simplified Chinese from a Japanese fallback font
    // (font-family in styles.css).
    textTheme: base.textTheme.apply(
      bodyColor: DiveColors.text,
      displayColor: DiveColors.text,
      fontFamilyFallback: cjkFontFallback,
    ),
    textSelectionTheme: const TextSelectionThemeData(
      cursorColor: DiveColors.accent,
      selectionColor: Color(0x552DD4BF),
    ),
    scrollbarTheme: ScrollbarThemeData(
      thumbColor: const WidgetStatePropertyAll(DiveColors.scrollbar),
      thickness: const WidgetStatePropertyAll(8),
      radius: const Radius.circular(999),
    ),
    tooltipTheme: const TooltipThemeData(
      decoration: BoxDecoration(
        color: Color(0xFF15233B),
        borderRadius: BorderRadius.all(Radius.circular(8)),
      ),
      textStyle: TextStyle(color: DiveColors.text, fontSize: 12, fontFamilyFallback: cjkFontFallback),
    ),
  );
}

const cardGradient = LinearGradient(
  begin: Alignment.topCenter,
  end: Alignment.bottomCenter,
  colors: [Color(0xF515233B), Color(0xF50F192C)],
);

BoxDecoration cardDecoration({
  Gradient gradient = cardGradient,
  Color border = DiveColors.panelBorder,
}) =>
    BoxDecoration(
      gradient: gradient,
      border: Border.all(color: border),
      borderRadius: BorderRadius.circular(16),
      boxShadow: const [
        BoxShadow(color: Color(0x38000000), blurRadius: 40, offset: Offset(0, 18)),
      ],
    );
