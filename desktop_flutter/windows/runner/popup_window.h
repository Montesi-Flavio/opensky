#ifndef RUNNER_POPUP_WINDOW_H_
#define RUNNER_POPUP_WINDOW_H_

#include <flutter/encodable_value.h>
#include <flutter/flutter_view_controller.h>
#include <flutter/method_channel.h>
#include <windows.h>

#include <memory>
#include <optional>
#include <string>
#include <vector>

// Receives what a popup's Dart side reports.
class PopupHost {
 public:
  virtual ~PopupHost() = default;
  virtual void OnPopupMessage(const std::string& message) = 0;
  virtual void OnPopupFocus(bool focused) = 0;
  virtual void OnPopupMoved() = 0;
};

// A borderless, always-on-top window hosting a Flutter engine that runs one
// popup entrypoint (Dive Bar, Dive Overlay, Confirm Pill). It lives in its
// own process: Flutter engines in one process share ANGLE's D3D11 device,
// and their raster threads crash when two of them draw at once.
class PopupWindow {
 public:
  struct Options {
    std::string id;
    std::string entrypoint;
    RECT bounds{};  // physical pixels
    bool focusable = true;
    bool click_through = false;
  };

  PopupWindow(PopupHost* host, Options options);
  ~PopupWindow();

  bool Create(bool content_protection);
  void SetBounds(const RECT& bounds);
  void Show(bool activate);
  void Hide();
  void SetClickThrough(bool enabled);
  void SetHitRegions(std::optional<std::vector<RECT>> regions);
  void Send(const std::string& message);
  void SetContentProtection(bool enabled);

  HWND hwnd() const { return hwnd_; }

 private:
  static LRESULT CALLBACK WndProc(HWND hwnd, UINT message, WPARAM wparam,
                                  LPARAM lparam) noexcept;
  LRESULT HandleMessage(HWND hwnd, UINT message, WPARAM wparam,
                        LPARAM lparam) noexcept;
  void ApplyExStyle();
  void UpdateHitTest();

  PopupHost* host_;
  Options options_;
  HWND hwnd_ = nullptr;
  HWND child_ = nullptr;
  bool click_through_ = false;
  bool pass_through_now_ = false;
  std::optional<std::vector<RECT>> hit_regions_;  // logical, window-relative
  std::unique_ptr<flutter::FlutterViewController> controller_;
  std::unique_ptr<flutter::MethodChannel<flutter::EncodableValue>> channel_;
};

#endif  // RUNNER_POPUP_WINDOW_H_
