import 'dart:async';
import 'dart:ui' show AppExitResponse;

import 'package:material_ui/material_ui.dart';

import 'src/app_controller.dart';
import 'src/paths.dart';
import 'src/sidecar_client.dart';
import 'src/theme.dart';
import 'src/ui/home_page.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final paths = await resolveDivePaths();
  final client = SidecarClient(
    binaryPath: paths.sidecarBinary,
    args: paths.sidecarArgs,
    logPath: paths.logPath,
  );
  final controller = AppController(client: client, dataDir: paths.dataDir);
  runApp(DiveApp(controller: controller));
  unawaited(controller.init());
}

class DiveApp extends StatefulWidget {
  const DiveApp({super.key, required this.controller});

  final AppController controller;

  @override
  State<DiveApp> createState() => _DiveAppState();
}

class _DiveAppState extends State<DiveApp> {
  late final AppLifecycleListener _lifecycle;

  @override
  void initState() {
    super.initState();
    // Closing the window asks to exit: stop the sidecar first, like Electron's
    // before-quit handler. The sidecar also exits on its own when stdin closes.
    _lifecycle = AppLifecycleListener(onExitRequested: () async {
      await widget.controller.shutdown();
      return AppExitResponse.exit;
    });
  }

  @override
  void dispose() {
    _lifecycle.dispose();
    widget.controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'iCode Dive',
      debugShowCheckedModeBanner: false,
      theme: buildDiveTheme(),
      home: HomePage(controller: widget.controller),
    );
  }
}
