import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;

import 'paths.dart';

// Port of the RUNS_REVEAL, OPEN_DATA_FOLDER, LOGS_EXPORT and COPY_TEXT
// handlers in desktop/src/main/ipc/files.ts.

final _runIdPattern = RegExp(r'^[A-Za-z0-9._-]+$');

class DesktopActionException implements Exception {
  DesktopActionException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// The run.json of [runId], if [runId] is safe and the file exists.
String runFilePath(String dataDir, String runId) {
  if (!_runIdPattern.hasMatch(runId) || runId == '.' || runId == '..') {
    throw DesktopActionException('invalid runId');
  }
  final runFile = p.join(dataDir, 'runs', runId, 'run.json');
  if (!isInsideDir(runFile, dataDir) || !File(runFile).existsSync()) {
    throw DesktopActionException('Run folder not found');
  }
  return runFile;
}

/// Shows a saved run's folder in Explorer with run.json selected.
Future<void> revealRun(String dataDir, String runId) async {
  final runFile = runFilePath(dataDir, runId);
  // Explorer exits with 1 even on success, so the exit code is ignored.
  await Process.run('explorer.exe', ['/select,', runFile]);
}

Future<void> openDataFolder(String dataDir) async {
  await Directory(dataDir).create(recursive: true);
  await Process.run('explorer.exe', [dataDir]);
}

String _errorText(Object error) => error is FileSystemException ? error.message : '$error';

/// Every file directly in [logsDir], joined into one text bundle for a bug
/// report (same layout as the Electron shell's LOGS_EXPORT handler).
String buildLogBundle(String logsDir, {DateTime? now}) {
  final exported = (now ?? DateTime.now()).toUtc().toIso8601String();
  final bundle = StringBuffer('iCode Dive log export\nExported: $exported\nLogs directory: $logsDir\n\n');
  try {
    final dir = Directory(logsDir);
    if (dir.existsSync()) {
      final files = dir.listSync(followLinks: false).whereType<File>().toList()
        ..sort((left, right) => p.basename(left.path).compareTo(p.basename(right.path)));
      if (files.isEmpty) {
        bundle.write('(no log files found)\n');
      }
      for (final file in files) {
        final name = p.basename(file.path);
        try {
          final content = utf8.decode(file.readAsBytesSync(), allowMalformed: true);
          bundle.write('===== $name =====\n${content.trimRight()}\n\n');
        } on Object catch (error) {
          bundle.write('===== $name (unreadable: ${_errorText(error)}) =====\n\n');
        }
      }
    } else {
      bundle.write('(logs directory not found)\n');
    }
  } on Object catch (error) {
    bundle.write('(failed to read logs: ${_errorText(error)})\n');
  }
  return bundle.toString();
}

/// `icode-dive-logs-2026-01-02_03-04-05.log` for [now] in UTC.
String logExportFileName(DateTime now) {
  final stamp = now.toUtc().toIso8601String().replaceAll(RegExp(r'[:.]'), '-').replaceFirst('T', '_');
  return 'icode-dive-logs-${stamp.substring(0, 19)}.log';
}

typedef PickSavePath = Future<String?> Function({
  required String title,
  required String defaultPath,
  required String filterName,
  required List<String> extensions,
});

/// Bundles the logs and writes them where the user picks; returns the saved
/// path, or null when the dialog is canceled. The dialog starts in
/// [documentsDir] when it exists, else in [dataDir].
Future<String?> exportLogs({
  required String logsDir,
  required String dataDir,
  required String dialogTitle,
  required PickSavePath pickSavePath,
  Future<String?> Function()? documentsDir,
}) async {
  final bundle = buildLogBundle(logsDir);
  final now = DateTime.now();
  var defaultDir = dataDir;
  try {
    final documents = await documentsDir?.call();
    if (documents != null && documents.isNotEmpty) {
      await Directory(documents).create(recursive: true);
      defaultDir = documents;
    }
  } on Object {
    // Fall back to the local data directory when Documents is unavailable.
  }
  final target = await pickSavePath(
    title: dialogTitle,
    defaultPath: p.join(defaultDir, logExportFileName(now)),
    filterName: 'Log files',
    extensions: const ['log', 'txt'],
  );
  if (target == null || target.isEmpty) {
    return null;
  }
  await File(target).writeAsString(bundle);
  return target;
}

Future<void> copyText(String text) async {
  if (text.length > 2000000) {
    throw DesktopActionException('invalid text');
  }
  await Clipboard.setData(ClipboardData(text: text));
}
