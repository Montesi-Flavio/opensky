import 'dart:convert';
import 'dart:io';

import 'package:path/path.dart' as p;

import 'protocol.dart';

// Port of desktop/src/main/uiState.ts: where the Dive orb was dropped, kept in
// ui-state.json next to settings.json.

class BarPlacement {
  const BarPlacement({required this.anchor, required this.x, required this.y});

  final BarAnchor anchor;

  /// The orb's center in physical screen pixels.
  final double x;
  final double y;

  static BarPlacement? tryParse(Object? raw) {
    if (raw is! Map) return null;
    final anchor = BarAnchor.parse(raw['anchor']);
    final x = raw['x'];
    final y = raw['y'];
    if (anchor == null || x is! num || y is! num || !x.isFinite || !y.isFinite) return null;
    return BarPlacement(anchor: anchor, x: x.roundToDouble(), y: y.roundToDouble());
  }

  Map<String, Object> toJson() => {'anchor': anchor.wire, 'x': x.round(), 'y': y.round()};
}

BarPlacement? loadBarPlacement(String path) {
  try {
    final raw = jsonDecode(File(path).readAsStringSync());
    return raw is Map ? BarPlacement.tryParse(raw['barPlacement']) : null;
  } on Object {
    return null;
  }
}

void saveBarPlacement(String path, BarPlacement placement) {
  Directory(p.dirname(path)).createSync(recursive: true);
  final state = {'version': 1, 'barPlacement': placement.toJson()};
  final temp = File('$path.tmp')..writeAsStringSync('${const JsonEncoder.withIndent('  ').convert(state)}\n');
  temp.renameSync(path);
}
