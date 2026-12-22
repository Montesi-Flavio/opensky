import 'dart:async';
import 'dart:io' show Platform;

import 'package:material_ui/material_ui.dart';
import 'package:path_provider/path_provider.dart';

import 'src/app_controller.dart';
import 'src/console/console_page.dart';
import 'src/console/title_bar.dart';
import 'src/desktop_actions.dart' as actions;
import 'src/i18n/i18n.dart';
import 'src/onboarding/onboarding_page.dart';
import 'src/paths.dart';
import 'src/popups/bar_app.dart';
import 'src/popups/overlay_app.dart';
import 'src/popups/pill_app.dart';
import 'src/popups/popup_common.dart';
import 'src/secrets.dart';
import 'src/settings.dart';
import 'src/shell/native_shell.dart';
import 'src/shell/popup_channel.dart';
import 'src/shell/shell_controller.dart';
import 'src/sidecar_client.dart';
import 'src/theme.dart';

/// The Console engine. It owns the sidecar, the realtime session (microphone
/// and spoken replies) and every popup window, like Electron's main process. Quitting goes through the tray
/// menu (ShellController.shutdownAndQuit); closing the Console hides it.
Future<void> main(List<String> args) async {
  WidgetsFlutterBinding.ensureInitialized();
  final paths = await resolveDivePaths(userDataDir: userDataDirFromArgs(args));
  final controller = AppController(
    sidecarFactory: (args, environment) => SidecarClient(
      binaryPath: paths.sidecarBinary,
      args: args,
      logPath: paths.logPath,
      environment: environment,
    ),
    dataDir: paths.dataDir,
    settingsPath: paths.settingsPath,
    secrets: SecretStore(paths.secretsPath, const MethodChannelCipher()),
  );
  final shell = ShellController(app: controller, shell: MethodChannelShell());
  runApp(DiveConsoleApp(controller: controller, shell: shell, logsDir: paths.logsDir));
  await controller.init();
  await shell.start();
}

/// Dive Bar popup engine.
@pragma('vm:entry-point')
void barMain(List<String> args) {
  WidgetsFlutterBinding.ensureInitialized();
  final channel = PopupChannel();
  runApp(PopupRoot(title: 'Dive Bar', messages: channel.messages, child: BarApp(channel: channel)));
}

/// Confirm Pill popup engine.
@pragma('vm:entry-point')
void pillMain(List<String> args) {
  WidgetsFlutterBinding.ensureInitialized();
  final channel = PopupChannel();
  runApp(PopupRoot(title: 'Confirm Pill', messages: channel.messages, child: PillApp(channel: channel)));
}

/// Dive Overlay popup engine (one per display).
@pragma('vm:entry-point')
void overlayMain(List<String> args) {
  WidgetsFlutterBinding.ensureInitialized();
  final channel = PopupChannel();
  runApp(PopupRoot(title: 'Dive Overlay', messages: channel.messages, child: OverlayApp(channel: channel)));
}

class DiveConsoleApp extends StatelessWidget {
  const DiveConsoleApp({super.key, required this.controller, required this.shell, required this.logsDir});

  final AppController controller;
  final ShellController shell;
  final String logsDir;

  Future<void> _save(
    AppSettings next,
    SecretUpdate? secret,
    void Function(String stage, [String? message]) onProgress,
  ) =>
      shell.saveSettings(next, secret: secret, onProgress: onProgress);

  Future<void> _openExternal(String url) async {
    // Same allowlist as the Electron shell's OPEN_EXTERNAL handler.
    final target = Uri.tryParse(url);
    if (target == null || target.scheme != 'https' || !_externalHosts.contains(target.host.toLowerCase())) {
      throw ArgumentError('url is not allowed');
    }
    await shell.shell.openUrl(target.toString());
  }

  Future<String?> _exportLogs(String dialogTitle) => actions.exportLogs(
        logsDir: logsDir,
        dataDir: controller.dataDir,
        dialogTitle: dialogTitle,
        pickSavePath: shell.shell.saveFileDialog,
        documentsDir: () async => (await getApplicationDocumentsDirectory()).path,
      );

  static String get _platform => switch (Platform.operatingSystem) {
        'windows' => 'win32',
        'macos' => 'darwin',
        final other => other,
      };

  static const _externalHosts = {
    'icodehq.vercel.app',
    'github.com',
    'bailian.console.aliyun.com',
    'help.aliyun.com',
    'aistudio.google.com',
  };

  @override
  Widget build(BuildContext context) {
    return DiveI18nScope(
      locale: controller.locale,
      child: _app(),
    );
  }

  Widget _app() {
    return MaterialApp(
      title: 'iCode Dive',
      debugShowCheckedModeBanner: false,
      theme: buildDiveTheme(),
      home: Scaffold(
        body: ValueListenableBuilder<OnboardingSession?>(
          valueListenable: shell.onboarding,
          builder: (context, session, _) => Stack(
            fit: StackFit.expand,
            children: [
              // The Console stays mounted under the setup guide so it keeps its
              // state and its command subscription.
              Offstage(
                offstage: session != null,
                child: TickerMode(
                  enabled: session == null,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      TitleBar(controls: shell),
                      Expanded(
                        child: ConsolePage(
                          app: controller,
                          commands: shell.consoleCommands,
                          saveSettings: _save,
                          openOnboarding: () => unawaited(shell.openOnboarding()),
                          openExternal: _openExternal,
                          exportLogs: _exportLogs,
                          continueConversation: (runId) => unawaited(shell.continueConversation(runId)),
                          platform: _platform,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
              if (session != null)
                OnboardingPage(
                  key: ValueKey('onboarding-${session.id}'),
                  host: shell,
                  windowControls: shell,
                  openExternal: _openExternal,
                  platform: _platform,
                ),
            ],
          ),
        ),
      ),
    );
  }
}
