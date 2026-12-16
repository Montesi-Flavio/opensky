import 'dart:io' show Platform;

import 'package:material_ui/material_ui.dart';

import 'src/app_controller.dart';
import 'src/console/console_page.dart';
import 'src/paths.dart';
import 'src/popups/bar_app.dart';
import 'src/popups/overlay_app.dart';
import 'src/popups/pill_app.dart';
import 'src/popups/popup_common.dart';
import 'src/settings.dart';
import 'src/shell/native_shell.dart';
import 'src/shell/popup_channel.dart';
import 'src/shell/shell_controller.dart';
import 'src/sidecar_client.dart';
import 'src/theme.dart';

/// The Console engine. It owns the sidecar, the voice pipeline and every
/// popup window, like Electron's main process. Quitting goes through the tray
/// menu (ShellController.shutdownAndQuit); closing the Console hides it.
Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final paths = await resolveDivePaths();
  final controller = AppController(
    sidecarFactory: (args) => SidecarClient(
      binaryPath: paths.sidecarBinary,
      args: args,
      logPath: paths.logPath,
    ),
    dataDir: paths.dataDir,
    settingsPath: paths.settingsPath,
    whisperResolver: () => resolveWhisperPaths(
      baseDir: paths.whisperDir,
      env: Platform.environment,
    ),
  );
  final shell = ShellController(app: controller, shell: MethodChannelShell());
  runApp(DiveConsoleApp(controller: controller, shell: shell));
  await controller.init();
  await shell.start();
}

/// Dive Bar popup engine.
@pragma('vm:entry-point')
void barMain(List<String> args) {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(PopupRoot(title: 'Dive Bar', child: BarApp(channel: PopupChannel())));
}

/// Confirm Pill popup engine.
@pragma('vm:entry-point')
void pillMain(List<String> args) {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(PopupRoot(title: 'Confirm Pill', child: PillApp(channel: PopupChannel())));
}

/// Dive Overlay popup engine (one per display).
@pragma('vm:entry-point')
void overlayMain(List<String> args) {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(PopupRoot(title: 'Dive Overlay', child: OverlayApp(channel: PopupChannel())));
}

class DiveConsoleApp extends StatelessWidget {
  const DiveConsoleApp({super.key, required this.controller, required this.shell});

  final AppController controller;
  final ShellController shell;

  Future<void> _save(AppSettings next, void Function(String stage, [String? message]) onProgress) =>
      shell.saveSettings(next, onProgress: onProgress);

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'iCode Dive',
      debugShowCheckedModeBanner: false,
      theme: buildDiveTheme(),
      home: Scaffold(
        body: ConsolePage(
          app: controller,
          commands: shell.consoleCommands,
          confirm: shell.confirm,
          saveSettings: _save,
          pttSupported: Platform.isWindows,
        ),
      ),
    );
  }
}
