import 'dart:io';

import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;

import 'paths.dart';

// Port of the RUNS_REVEAL, OPEN_DATA_FOLDER and COPY_TEXT handlers in
// desktop/src/main/main.ts.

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

Future<void> copyText(String text) async {
  if (text.length > 2000000) {
    throw DesktopActionException('invalid text');
  }
  await Clipboard.setData(ClipboardData(text: text));
}
