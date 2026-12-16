#include "popup_window.h"

#include <dwmapi.h>
#include <flutter/dart_project.h>
#include <flutter/standard_method_codec.h>

#include "resource.h"
#include "window_util.h"

namespace {

using flutter::EncodableValue;

constexpr wchar_t kPopupClassName[] = L"DIVE_POPUP_WINDOW";
constexpr UINT kDragMessage = WM_APP + 4;
constexpr UINT_PTR kHitTestTimer = 1;

void RegisterPopupClass() {
  static bool registered = false;
  if (registered) {
    return;
  }
  WNDCLASSEX window_class{};
  window_class.cbSize = sizeof(window_class);
  window_class.lpfnWndProc = DefWindowProc;
  window_class.hInstance = GetModuleHandle(nullptr);
  window_class.hCursor = LoadCursor(nullptr, IDC_ARROW);
  window_class.lpszClassName = kPopupClassName;
  window_class.hIcon = LoadIcon(window_class.hInstance, MAKEINTRESOURCE(IDI_APP_ICON));
  RegisterClassEx(&window_class);
  registered = true;
}

}  // namespace

PopupWindow::PopupWindow(PopupHost* host, Options options)
    : host_(host), options_(std::move(options)) {}

PopupWindow::~PopupWindow() {
  if (hwnd_) {
    KillTimer(hwnd_, kHitTestTimer);
  }
  channel_ = nullptr;
  controller_ = nullptr;
  if (hwnd_) {
    SetWindowLongPtr(hwnd_, GWLP_USERDATA, 0);
    DestroyWindow(hwnd_);
    hwnd_ = nullptr;
  }
}

bool PopupWindow::Create(bool content_protection) {
  RegisterPopupClass();
  DWORD ex_style = WS_EX_TOOLWINDOW | WS_EX_TOPMOST;
  if (!options_.focusable) {
    ex_style |= WS_EX_NOACTIVATE;
  }
  const RECT& b = options_.bounds;
  hwnd_ = CreateWindowEx(ex_style, kPopupClassName, L"iCode Dive", WS_POPUP,
                         b.left, b.top, b.right - b.left, b.bottom - b.top,
                         nullptr, nullptr, GetModuleHandle(nullptr), nullptr);
  if (!hwnd_) {
    return false;
  }
  SetWindowLongPtr(hwnd_, GWLP_USERDATA, reinterpret_cast<LONG_PTR>(this));
  SetWindowLongPtr(hwnd_, GWLP_WNDPROC, reinterpret_cast<LONG_PTR>(WndProc));

  // Let DWM blend the Flutter surface with what is behind the window.
  MARGINS margins = {-1, -1, -1, -1};
  DwmExtendFrameIntoClientArea(hwnd_, &margins);
  DWM_WINDOW_CORNER_PREFERENCE corners = DWMWCP_DONOTROUND;
  DwmSetWindowAttribute(hwnd_, DWMWA_WINDOW_CORNER_PREFERENCE, &corners,
                        sizeof(corners));
  COLORREF border = DWMWA_COLOR_NONE;
  DwmSetWindowAttribute(hwnd_, DWMWA_BORDER_COLOR, &border, sizeof(border));

  flutter::DartProject project(L"data");
  project.set_dart_entrypoint(options_.entrypoint);
  project.set_dart_entrypoint_arguments({options_.id});
  controller_ = std::make_unique<flutter::FlutterViewController>(
      b.right - b.left, b.bottom - b.top, project);
  if (!controller_->engine() || !controller_->view()) {
    controller_ = nullptr;
    return false;
  }
  child_ = controller_->view()->GetNativeWindow();
  SetParent(child_, hwnd_);
  RECT client;
  GetClientRect(hwnd_, &client);
  MoveWindow(child_, 0, 0, client.right, client.bottom, TRUE);

  channel_ = std::make_unique<flutter::MethodChannel<EncodableValue>>(
      controller_->engine()->messenger(), "dive/window",
      &flutter::StandardMethodCodec::GetInstance());
  channel_->SetMethodCallHandler(
      [this](const flutter::MethodCall<EncodableValue>& call,
             std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
        if (call.method_name() == "send") {
          if (auto text = std::get_if<std::string>(call.arguments())) {
            host_->OnPopupMessage(*text);
          }
          result->Success();
          return;
        }
        if (call.method_name() == "startDrag") {
          // Run the move loop outside the engine callback.
          PostMessage(hwnd_, kDragMessage, 0, 0);
          result->Success();
          return;
        }
        result->NotImplemented();
      });

  SetContentProtection(content_protection);
  SetClickThrough(options_.click_through);
  return true;
}

void PopupWindow::SetBounds(const RECT& bounds) {
  if (!hwnd_) {
    return;
  }
  SetWindowPos(hwnd_, HWND_TOPMOST, bounds.left, bounds.top,
               bounds.right - bounds.left, bounds.bottom - bounds.top,
               SWP_NOACTIVATE);
}

void PopupWindow::Show(bool activate) {
  if (!hwnd_) {
    return;
  }
  if (activate && options_.focusable) {
    ShowWindow(hwnd_, SW_SHOW);
    SetWindowPos(hwnd_, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE);
    ForceForeground(hwnd_);
    if (child_) {
      SetFocus(child_);
    }
  } else {
    ShowWindow(hwnd_, SW_SHOWNOACTIVATE);
    SetWindowPos(hwnd_, HWND_TOPMOST, 0, 0, 0, 0,
                 SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE);
  }
  if (controller_) {
    controller_->ForceRedraw();
  }
}

void PopupWindow::Hide() {
  if (hwnd_) {
    ShowWindow(hwnd_, SW_HIDE);
  }
}

void PopupWindow::SetClickThrough(bool enabled) {
  click_through_ = enabled;
  if (!hwnd_) {
    return;
  }
  if (enabled && hit_regions_.has_value()) {
    SetTimer(hwnd_, kHitTestTimer, 40, nullptr);
    UpdateHitTest();
    return;
  }
  KillTimer(hwnd_, kHitTestTimer);
  pass_through_now_ = enabled;
  ApplyExStyle();
}

void PopupWindow::SetHitRegions(std::optional<std::vector<RECT>> regions) {
  hit_regions_ = std::move(regions);
  SetClickThrough(click_through_);
}

void PopupWindow::UpdateHitTest() {
  POINT cursor;
  RECT window;
  if (!GetCursorPos(&cursor) || !GetWindowRect(hwnd_, &window)) {
    return;
  }
  const double scale = ScaleFor(hwnd_);
  bool over_control = false;
  if (hit_regions_.has_value()) {
    for (const RECT& region : *hit_regions_) {
      const LONG left = window.left + static_cast<LONG>(region.left * scale);
      const LONG top = window.top + static_cast<LONG>(region.top * scale);
      const LONG right = window.left + static_cast<LONG>(region.right * scale);
      const LONG bottom = window.top + static_cast<LONG>(region.bottom * scale);
      if (cursor.x >= left && cursor.x < right && cursor.y >= top &&
          cursor.y < bottom) {
        over_control = true;
        break;
      }
    }
  }
  const bool pass_through = !over_control;
  if (pass_through != pass_through_now_) {
    pass_through_now_ = pass_through;
    ApplyExStyle();
  }
}

void PopupWindow::ApplyExStyle() {
  LONG_PTR ex_style = GetWindowLongPtr(hwnd_, GWL_EXSTYLE);
  LONG_PTR next = pass_through_now_
                      ? (ex_style | WS_EX_LAYERED | WS_EX_TRANSPARENT)
                      : (ex_style & ~(WS_EX_LAYERED | WS_EX_TRANSPARENT));
  if (next == ex_style) {
    return;
  }
  SetWindowLongPtr(hwnd_, GWL_EXSTYLE, next);
  if (next & WS_EX_LAYERED) {
    SetLayeredWindowAttributes(hwnd_, 0, 255, LWA_ALPHA);
  }
  SetWindowPos(hwnd_, nullptr, 0, 0, 0, 0,
               SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE |
                   SWP_FRAMECHANGED);
}

void PopupWindow::Send(const std::string& message) {
  if (channel_) {
    channel_->InvokeMethod("message", std::make_unique<EncodableValue>(message));
  }
}

void PopupWindow::SetContentProtection(bool enabled) {
  ApplyDisplayAffinity(hwnd_, enabled);
}

// static
LRESULT CALLBACK PopupWindow::WndProc(HWND hwnd, UINT message, WPARAM wparam,
                                      LPARAM lparam) noexcept {
  auto that = reinterpret_cast<PopupWindow*>(GetWindowLongPtr(hwnd, GWLP_USERDATA));
  if (that) {
    return that->HandleMessage(hwnd, message, wparam, lparam);
  }
  return DefWindowProc(hwnd, message, wparam, lparam);
}

LRESULT PopupWindow::HandleMessage(HWND hwnd, UINT message, WPARAM wparam,
                                   LPARAM lparam) noexcept {
  if (controller_) {
    std::optional<LRESULT> result =
        controller_->HandleTopLevelWindowProc(hwnd, message, wparam, lparam);
    if (result) {
      return *result;
    }
  }
  switch (message) {
    case WM_SIZE:
      if (child_) {
        RECT client;
        GetClientRect(hwnd, &client);
        MoveWindow(child_, 0, 0, client.right, client.bottom, TRUE);
      }
      return 0;
    case WM_MOUSEACTIVATE:
      if (!options_.focusable) {
        return MA_NOACTIVATE;
      }
      break;
    case WM_ACTIVATE: {
      const bool active = LOWORD(wparam) != WA_INACTIVE;
      if (active && child_) {
        SetFocus(child_);
      }
      host_->OnPopupFocus(active);
      return 0;
    }
    case WM_TIMER:
      if (wparam == kHitTestTimer) {
        UpdateHitTest();
        return 0;
      }
      break;
    case WM_DPICHANGED:
      // The Dart side positions popups itself.
      return 0;
    case kDragMessage:
      ReleaseCapture();
      SendMessage(hwnd, WM_SYSCOMMAND, SC_MOVE | HTCAPTION, 0);
      return 0;
    case WM_EXITSIZEMOVE:
      host_->OnPopupMoved();
      return 0;
    case WM_CLOSE:
      Hide();
      return 0;
    case WM_FONTCHANGE:
      if (controller_) {
        controller_->engine()->ReloadSystemFonts();
      }
      break;
  }
  return DefWindowProc(hwnd, message, wparam, lparam);
}
