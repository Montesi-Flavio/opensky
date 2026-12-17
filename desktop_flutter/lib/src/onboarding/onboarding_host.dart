import '../app_controller.dart';
import '../settings.dart';

// What the setup guide needs from the desktop shell: the parts of
// desktop/src/main/main.ts that serve onboarding.html.

abstract interface class OnboardingHost {
  AppController get app;

  /// Saves settings and the realtime API key change, then restarts the runtime.
  Future<void> saveSettings(
    AppSettings next, {
    SecretUpdate? secret,
    void Function(String stage, [String? message])? onProgress,
  });

  /// Closes the guide after Finish.
  void finishOnboarding();

  /// Closes the guide without finishing (the window's close button). On the
  /// first run this quits the app.
  void closeOnboarding();
}
