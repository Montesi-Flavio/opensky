import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

class DivePaths {
  const DivePaths({
    required this.dataDir,
    required this.logPath,
    required this.settingsPath,
    required this.secretsPath,
    required this.sidecarBinary,
    required this.whisperDir,
  });

  final String dataDir;
  final String logPath;
  final String settingsPath;

  /// The DPAPI-encrypted provider API key (see secrets.dart).
  final String secretsPath;
  final String sidecarBinary;

  /// Folder with whisper.cpp's manifest.json, if one was found.
  final String? whisperDir;
}

String? _nonEmpty(String? value) => value == null || value.isEmpty ? null : value;

/// The profile folder from `--user-data-dir=<path>` (Electron's switch, used by
/// the smoke test for a throwaway profile), or null.
String? userDataDirFromArgs(List<String> args) {
  for (final arg in args) {
    if (arg.startsWith('--user-data-dir=')) {
      return _nonEmpty(arg.substring('--user-data-dir='.length).trim());
    }
  }
  return null;
}

Future<DivePaths> resolveDivePaths({String? userDataDir}) async {
  final support = userDataDir != null
      ? await Directory(p.absolute(userDataDir)).create(recursive: true)
      : await getApplicationSupportDirectory();
  final dataDir = p.join(support.path, 'data');
  await Directory(dataDir).create(recursive: true);

  final env = Platform.environment;
  return DivePaths(
    dataDir: dataDir,
    logPath: p.join(support.path, 'logs', 'sidecar.log'),
    settingsPath: p.join(support.path, 'settings.json'),
    secretsPath: p.join(support.path, 'secrets.json'),
    sidecarBinary: resolveSidecarBinary(env),
    whisperDir: resolveWhisperDir(),
  );
}

String get _sidecarExecutable => Platform.isWindows ? 'icode-dive-sidecar.exe' : 'icode-dive-sidecar';

/// Candidate locations of a file the app depends on.
///
/// Release builds only use the copy bundled next to the executable: searching
/// other folders would let anyone who can write to one of them (for example
/// `C:\`) plant a binary the app then runs. Debug and profile builds look in
/// `<repo>/sidecar/bin/...` first, where `<repo>` is the parent of this Flutter
/// project, found from the executable or the working directory.
List<String> _candidates(List<String> bundled, List<String> development) {
  final exeDir = p.dirname(Platform.resolvedExecutable);
  final bundledPath = p.joinAll([exeDir, ...bundled]);
  if (kReleaseMode) {
    return [bundledPath];
  }
  final developmentPaths = <String>{
    for (final start in [exeDir, Directory.current.path])
      if (_projectRoot(start) case final root?)
        p.joinAll([p.dirname(root), 'sidecar', 'bin', ...development]),
  };
  return [...developmentPaths, bundledPath];
}

/// The nearest folder at or above [start] holding this project's pubspec.yaml.
String? _projectRoot(String start) {
  var dir = p.normalize(p.absolute(start));
  while (true) {
    final pubspec = File(p.join(dir, 'pubspec.yaml'));
    if (pubspec.existsSync() && pubspec.readAsStringSync().contains('name: icode_dive_desktop')) {
      return dir;
    }
    final parent = p.dirname(dir);
    if (parent == dir) {
      return null;
    }
    dir = parent;
  }
}

/// Finds the sidecar: `ICODE_DIVE_SIDECAR`, else the first existing candidate.
String resolveSidecarBinary(Map<String, String> env) {
  final override = _nonEmpty(env['ICODE_DIVE_SIDECAR']);
  if (override != null) {
    return override;
  }
  final candidates = _candidates(['sidecar', _sidecarExecutable], [_sidecarExecutable]);
  return candidates.firstWhere(
    (candidate) => File(candidate).existsSync(),
    orElse: () => p.join(p.dirname(Platform.resolvedExecutable), 'sidecar', _sidecarExecutable),
  );
}

/// Finds the folder written by `sidecar/scripts/fetch-whisper.mjs`.
String? resolveWhisperDir() {
  for (final manifest in _candidates(['whisper', 'manifest.json'], ['whisper', 'manifest.json'])) {
    if (File(manifest).existsSync()) {
      return p.dirname(manifest);
    }
  }
  return null;
}

/// Whether [target] is [base] or inside it. Case-insensitive on Windows.
bool isInsideDir(String target, String base) {
  final resolvedTarget = p.normalize(p.absolute(target));
  final resolvedBase = p.normalize(p.absolute(base));
  return p.equals(resolvedTarget, resolvedBase) || p.isWithin(resolvedBase, resolvedTarget);
}
