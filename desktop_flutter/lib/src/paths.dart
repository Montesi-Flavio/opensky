import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

class DivePaths {
  const DivePaths({
    required this.dataDir,
    required this.logPath,
    required this.sidecarBinary,
    required this.sidecarArgs,
  });

  final String dataDir;
  final String logPath;
  final String sidecarBinary;
  final List<String> sidecarArgs;
}

String? _nonEmpty(String? value) => value == null || value.isEmpty ? null : value;

Future<DivePaths> resolveDivePaths() async {
  final support = await getApplicationSupportDirectory();
  final dataDir = p.join(support.path, 'data');
  await Directory(dataDir).create(recursive: true);

  final env = Platform.environment;
  return DivePaths(
    dataDir: dataDir,
    logPath: p.join(support.path, 'logs', 'sidecar.log'),
    sidecarBinary: resolveSidecarBinary(env),
    sidecarArgs: [
      '--policy',
      _nonEmpty(env['ICODE_DIVE_POLICY']) ?? 'review',
      '--data-dir',
      dataDir,
      '--bridge',
      _nonEmpty(env['ICODE_DIVE_BRIDGE']) ?? 'auto',
      if (Platform.isWindows && env['ICODE_DIVE_PTT'] != 'off') '--ptt',
    ],
  );
}

/// Finds the sidecar: `ICODE_DIVE_SIDECAR`, then the copy bundled next to the
/// app (preferred in release builds), then `sidecar/bin` in a parent folder of
/// the app or the working directory (preferred in development).
String resolveSidecarBinary(Map<String, String> env) {
  final override = _nonEmpty(env['ICODE_DIVE_SIDECAR']);
  if (override != null) {
    return override;
  }
  final executable = Platform.isWindows ? 'icode-dive-sidecar.exe' : 'icode-dive-sidecar';
  final exeDir = p.dirname(Platform.resolvedExecutable);
  final bundled = p.join(exeDir, 'sidecar', executable);

  final development = <String>[];
  for (final start in {exeDir, Directory.current.path}) {
    var dir = p.absolute(start);
    while (true) {
      development.add(p.join(dir, 'sidecar', 'bin', executable));
      final parent = p.dirname(dir);
      if (parent == dir) {
        break;
      }
      dir = parent;
    }
  }

  final candidates = kReleaseMode ? [bundled, ...development] : [...development, bundled];
  for (final candidate in candidates) {
    if (File(candidate).existsSync()) {
      return candidate;
    }
  }
  return bundled;
}

/// Whether [target] is [base] or inside it. Case-insensitive on Windows.
bool isInsideDir(String target, String base) {
  final resolvedTarget = p.normalize(p.absolute(target));
  final resolvedBase = p.normalize(p.absolute(base));
  return p.equals(resolvedTarget, resolvedBase) || p.isWithin(resolvedBase, resolvedTarget);
}
