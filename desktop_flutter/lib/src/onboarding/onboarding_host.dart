import '../app_controller.dart';
import '../models.dart';
import '../settings.dart';

// What the setup guide (UI-4.1) needs from the desktop shell: the parts of
// desktop/src/main/main.ts that serve onboarding.html.

/// Something the shell forwards to the setup guide while it is open.
sealed class OnboardingSignal {
  const OnboardingSignal();
}

class OnboardingTranscript extends OnboardingSignal {
  const OnboardingTranscript(this.text, {this.durationMs, this.processingMs});

  final String text;
  final int? durationMs;
  final int? processingMs;
}

class OnboardingVoiceError extends OnboardingSignal {
  const OnboardingVoiceError(this.message);

  final String message;
}

/// Push-to-talk: `pressed`, `released` or `stop`.
class OnboardingPtt extends OnboardingSignal {
  const OnboardingPtt(this.action);

  final String action;
}

class OnboardingPreviewEvent extends OnboardingSignal {
  const OnboardingPreviewEvent(this.event);

  final PreviewEvent event;
}

class OnboardingPreviewEnd extends OnboardingSignal {
  const OnboardingPreviewEnd(this.end);

  final PreviewEnd end;
}

abstract interface class OnboardingHost {
  AppController get app;

  Stream<OnboardingSignal> get onboardingSignals;

  /// Saves settings and the API key change, then restarts the runtime.
  Future<void> saveSettings(
    AppSettings next, {
    SecretUpdate? secret,
    void Function(String stage, [String? message])? onProgress,
  });

  /// Hides the setup window, observes the foreground window once and asks the
  /// model what it would do. The result arrives as [OnboardingPreviewEnd].
  Future<PreviewStartResult> startDryRunPreview(String text);

  /// Closes the guide after Finish.
  void finishOnboarding();

  /// Closes the guide without finishing (the window's close button). On the
  /// first run this quits the app.
  void closeOnboarding();
}
