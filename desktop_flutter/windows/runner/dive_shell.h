#ifndef RUNNER_DIVE_SHELL_H_
#define RUNNER_DIVE_SHELL_H_

#include <flutter/dart_project.h>
#include <flutter/encodable_value.h>
#include <flutter/flutter_view_controller.h>
#include <flutter/method_channel.h>
#include <windows.h>
#include <shellapi.h>

#include <deque>
#include <functional>
#include <map>
#include <memory>
#include <optional>
#include <string>
#include <vector>

#include "audio_output.h"
#include "popup_proxy.h"

// Native desktop services for the Dart side: popup windows, the tray icon,
// the global shortcut, close-to-tray, single-instance activation and
// capture protection.
class DiveShell {
 public:
  DiveShell(flutter::FlutterViewController* controller, HWND main_window);
  ~DiveShell();

  // Call once the main window routes its messages to HandleMainMessage.
  void Start();

  // Handles messages of the main window. Returns a value when consumed.
  std::optional<LRESULT> HandleMainMessage(HWND hwnd, UINT message,
                                           WPARAM wparam, LPARAM lparam);

  // Sends {type: ..., ...} to the main engine.
  void Emit(flutter::EncodableMap event);

  // Registered message other instances post to the running one.
  static UINT SecondInstanceMessage();

  // Exit code requested by shell.quit (the smoke test exits with 1 on failure).
  static int ExitCode();

 private:
  void HandleCall(
      const std::string& method, const flutter::EncodableMap& args,
      std::unique_ptr<flutter::MethodResult<flutter::EncodableValue>> result);
  void RunTasks();
  void DrainPopupInbox();
  PopupProxy* FindPopup(const flutter::EncodableMap& args);
  void SetTray(const flutter::EncodableMap& args);
  void RemoveTray();
  void ShowTrayMenu();
  void ApplyContentProtection();
  // Frameless main window (custom title bar drawn by the Dart side).
  std::optional<LRESULT> HandleFrameMessage(HWND hwnd, UINT message, WPARAM wparam,
                                            LPARAM lparam);
  void ApplyLayout(const flutter::EncodableMap& args);
  void EmitMaximized();

  HWND main_window_;
  std::unique_ptr<flutter::MethodChannel<flutter::EncodableValue>> channel_;
  std::map<std::string, std::unique_ptr<PopupProxy>> popups_;
  std::shared_ptr<PopupInbox> popup_inbox_ = std::make_shared<PopupInbox>();
  // Kills the popup processes when this process ends, even on a crash.
  HANDLE popup_job_ = nullptr;
  bool close_to_tray_ = false;
  bool content_protection_ = true;
  AudioOutput audio_;
  bool tray_added_ = false;
  // Smallest size the user can resize the main window to, in logical pixels.
  int min_width_ = 840;
  int min_height_ = 600;
  bool last_maximized_ = false;
  NOTIFYICONDATA tray_{};
  struct TrayItem {
    std::string id;
    std::wstring label;
    bool enabled = true;
    bool separator = false;
  };
  std::vector<TrayItem> tray_items_;
  std::vector<int> hotkeys_;
  UINT taskbar_created_message_ = 0;
  // Calls are run from the message loop, outside the engine's own call stack.
  std::deque<std::function<void()>> tasks_;
};

#endif  // RUNNER_DIVE_SHELL_H_
