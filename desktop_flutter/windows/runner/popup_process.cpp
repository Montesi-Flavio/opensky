#include "popup_process.h"

#include <windows.h>

#include <cstdint>
#include <deque>
#include <memory>
#include <mutex>
#include <optional>
#include <sstream>

#include "popup_ipc.h"
#include "popup_window.h"

namespace {

constexpr wchar_t kCommandWindowClass[] = L"DIVE_POPUP_COMMANDS";
constexpr UINT kCommandMessage = WM_APP + 10;
constexpr UINT kPipeClosedMessage = WM_APP + 11;

std::optional<std::string> Flag(const std::vector<std::string>& args,
                                const std::string& prefix) {
  for (const std::string& arg : args) {
    if (arg.rfind(prefix, 0) == 0) {
      return arg.substr(prefix.size());
    }
  }
  return std::nullopt;
}

bool FlagBool(const std::vector<std::string>& args, const std::string& prefix,
              bool fallback) {
  auto value = Flag(args, prefix);
  return value ? *value == "1" : fallback;
}

HANDLE FlagHandle(const std::vector<std::string>& args, const std::string& prefix) {
  auto value = Flag(args, prefix);
  if (!value) {
    return nullptr;
  }
  try {
    return reinterpret_cast<HANDLE>(static_cast<uintptr_t>(std::stoull(*value)));
  } catch (...) {
    return nullptr;
  }
}

// Parses "l,t,r,b".
std::optional<RECT> ParseRect(const std::string& text) {
  RECT rect{};
  char comma = 0;
  std::istringstream in(text);
  if (in >> rect.left >> comma >> rect.top >> comma >> rect.right >> comma >>
      rect.bottom) {
    return rect;
  }
  return std::nullopt;
}

class PopupProcess : public PopupHost {
 public:
  PopupProcess(PopupWindow::Options options, bool protect, HANDLE in, HANDLE out)
      : options_(std::move(options)), protect_(protect), in_(in), out_(out) {}

  ~PopupProcess() override {
    if (reader_) {
      reader_->Stop();
    }
    popup_ = nullptr;
    if (command_window_) {
      DestroyWindow(command_window_);
    }
    if (in_) {
      CloseHandle(in_);
    }
    if (out_) {
      CloseHandle(out_);
    }
  }

  int Run() {
    if (!CreateCommandWindow()) {
      return EXIT_FAILURE;
    }
    popup_ = std::make_unique<PopupWindow>(this, options_);
    if (!popup_->Create(protect_)) {
      return EXIT_FAILURE;
    }
    popup_ipc::WriteFrame(
        out_, "hwnd",
        std::to_string(reinterpret_cast<uintptr_t>(popup_->hwnd())));

    HWND target = command_window_;
    auto pending = pending_;
    reader_ = std::make_unique<popup_ipc::LineReader>(
        in_,
        [target, pending](std::string line) {
          {
            std::lock_guard<std::mutex> lock(pending->mutex);
            pending->lines.push_back(std::move(line));
          }
          PostMessage(target, kCommandMessage, 0, 0);
        },
        [target]() { PostMessage(target, kPipeClosedMessage, 0, 0); });
    in_ = nullptr;  // owned by the reader

    MSG msg;
    while (GetMessage(&msg, nullptr, 0, 0)) {
      TranslateMessage(&msg);
      DispatchMessage(&msg);
    }
    return EXIT_SUCCESS;
  }

  // PopupHost:
  void OnPopupMessage(const std::string& message) override {
    popup_ipc::WriteFrame(out_, "message", message);
  }
  void OnPopupFocus(bool focused) override {
    popup_ipc::WriteFrame(out_, "focus", focused ? "1" : "0");
  }
  void OnPopupMoved() override { popup_ipc::WriteFrame(out_, "moved"); }

 private:
  struct Pending {
    std::mutex mutex;
    std::deque<std::string> lines;
  };

  bool CreateCommandWindow() {
    WNDCLASSEX window_class{};
    window_class.cbSize = sizeof(window_class);
    window_class.lpfnWndProc = CommandProc;
    window_class.hInstance = GetModuleHandle(nullptr);
    window_class.lpszClassName = kCommandWindowClass;
    RegisterClassEx(&window_class);
    // A message-only window rather than thread messages: those are dropped
    // while a modal loop (dragging the popup) runs.
    command_window_ = CreateWindowEx(0, kCommandWindowClass, L"", 0, 0, 0, 0, 0,
                                     HWND_MESSAGE, nullptr,
                                     GetModuleHandle(nullptr), nullptr);
    if (!command_window_) {
      return false;
    }
    SetWindowLongPtr(command_window_, GWLP_USERDATA, reinterpret_cast<LONG_PTR>(this));
    return true;
  }

  static LRESULT CALLBACK CommandProc(HWND hwnd, UINT message, WPARAM wparam,
                                      LPARAM lparam) noexcept {
    auto that = reinterpret_cast<PopupProcess*>(GetWindowLongPtr(hwnd, GWLP_USERDATA));
    if (that && message == kCommandMessage) {
      that->DrainCommands();
      return 0;
    }
    if (message == kPipeClosedMessage) {
      // The main process quit or crashed.
      PostQuitMessage(0);
      return 0;
    }
    return DefWindowProc(hwnd, message, wparam, lparam);
  }

  void DrainCommands() {
    std::deque<std::string> lines;
    {
      std::lock_guard<std::mutex> lock(pending_->mutex);
      lines.swap(pending_->lines);
    }
    for (const std::string& line : lines) {
      std::string command;
      std::string payload;
      popup_ipc::Decode(line, &command, &payload);
      Apply(command, payload);
    }
  }

  void Apply(const std::string& command, const std::string& payload) {
    if (!popup_) {
      return;
    }
    if (command == "bounds") {
      if (auto rect = ParseRect(payload)) {
        popup_->SetBounds(*rect);
      }
    } else if (command == "show") {
      popup_->Show(payload == "1");
    } else if (command == "hide") {
      popup_->Hide();
    } else if (command == "click") {
      popup_->SetClickThrough(payload == "1");
    } else if (command == "regions") {
      if (payload == "none") {
        popup_->SetHitRegions(std::nullopt);
        return;
      }
      std::vector<RECT> rects;
      std::istringstream in(payload);
      std::string item;
      while (std::getline(in, item, ';')) {
        if (auto rect = ParseRect(item)) {
          rects.push_back(*rect);
        }
      }
      popup_->SetHitRegions(std::move(rects));
    } else if (command == "protect") {
      popup_->SetContentProtection(payload == "1");
    } else if (command == "send") {
      popup_->Send(payload);
    } else if (command == "quit") {
      PostQuitMessage(0);
    }
  }

  PopupWindow::Options options_;
  bool protect_;
  HANDLE in_;
  HANDLE out_;
  HWND command_window_ = nullptr;
  std::shared_ptr<Pending> pending_ = std::make_shared<Pending>();
  std::unique_ptr<PopupWindow> popup_;
  std::unique_ptr<popup_ipc::LineReader> reader_;
};

}  // namespace

bool IsPopupProcess(const std::vector<std::string>& args) {
  return Flag(args, kPopupFlag).has_value();
}

int RunPopupProcess(const std::vector<std::string>& args) {
  HANDLE in = FlagHandle(args, "--pipe-in=");
  HANDLE out = FlagHandle(args, "--pipe-out=");
  if (!in || !out) {
    return EXIT_FAILURE;
  }
  PopupWindow::Options options;
  options.id = Flag(args, kPopupFlag).value_or("");
  options.entrypoint = Flag(args, "--entrypoint=").value_or("main");
  options.bounds = ParseRect(Flag(args, "--bounds=").value_or("")).value_or(RECT{0, 0, 1, 1});
  options.focusable = FlagBool(args, "--focusable=", true);
  options.click_through = FlagBool(args, "--click-through=", false);
  const bool protect = FlagBool(args, "--protect=", true);

  ::CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
  int code;
  {
    PopupProcess process(std::move(options), protect, in, out);
    code = process.Run();
  }
  ::CoUninitialize();
  return code;
}
