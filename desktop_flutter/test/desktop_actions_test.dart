import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/desktop_actions.dart';
import 'package:path/path.dart' as p;

void main() {
  late Directory root;

  setUp(() => root = Directory.systemTemp.createTempSync('dive-logs-'));
  tearDown(() => root.deleteSync(recursive: true));

  test('buildLogBundle joins the log files in name order', () {
    final logs = Directory(p.join(root.path, 'logs'))..createSync();
    File(p.join(logs.path, 'sidecar.log')).writeAsStringSync('line 1\nline 2\n\n');
    File(p.join(logs.path, 'a.txt')).writeAsStringSync('first');
    Directory(p.join(logs.path, 'nested')).createSync();

    final bundle = buildLogBundle(logs.path, now: DateTime.utc(2026, 1, 2, 3, 4, 5));
    expect(
      bundle,
      'iCode Dive log export\nExported: 2026-01-02T03:04:05.000Z\nLogs directory: ${logs.path}\n\n'
      '===== a.txt =====\nfirst\n\n'
      '===== sidecar.log =====\nline 1\nline 2\n\n',
    );
  });

  test('buildLogBundle notes an empty or missing logs folder', () {
    expect(buildLogBundle(root.path), endsWith('(no log files found)\n'));
    expect(buildLogBundle(p.join(root.path, 'missing')), endsWith('(logs directory not found)\n'));
  });

  test('logExportFileName stamps the UTC time', () {
    expect(logExportFileName(DateTime.utc(2026, 1, 2, 3, 4, 5, 678)), 'icode-dive-logs-2026-01-02_03-04-05.log');
  });

  test('exportLogs writes where the dialog points and starts in Documents', () async {
    final logs = Directory(p.join(root.path, 'logs'))..createSync();
    File(p.join(logs.path, 'sidecar.log')).writeAsStringSync('hello');
    final documents = p.join(root.path, 'Documents');
    final target = p.join(root.path, 'out.log');
    final dialogs = <(String, String, String, List<String>)>[];

    final saved = await exportLogs(
      logsDir: logs.path,
      dataDir: p.join(root.path, 'data'),
      dialogTitle: 'Export',
      documentsDir: () async => documents,
      pickSavePath: ({required title, required defaultPath, required filterName, required extensions}) async {
        dialogs.add((title, defaultPath, filterName, extensions));
        return target;
      },
    );

    expect(saved, target);
    expect(File(target).readAsStringSync(), contains('===== sidecar.log =====\nhello\n'));
    final (title, defaultPath, filterName, extensions) = dialogs.single;
    expect(title, 'Export');
    expect(p.dirname(defaultPath), documents);
    expect(p.basename(defaultPath), startsWith('icode-dive-logs-'));
    expect(filterName, 'Log files');
    expect(extensions, ['log', 'txt']);
  });

  test('exportLogs writes nothing when the dialog is canceled', () async {
    final saved = await exportLogs(
      logsDir: root.path,
      dataDir: root.path,
      dialogTitle: 'Export',
      pickSavePath: ({required title, required defaultPath, required filterName, required extensions}) async {
        expect(p.dirname(defaultPath), root.path, reason: 'no Documents folder: starts in the data folder');
        return null;
      },
    );
    expect(saved, isNull);
    expect(root.listSync(), isEmpty);
  });
}
