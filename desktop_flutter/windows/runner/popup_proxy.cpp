#include "popup_proxy.h"

#include <flutter_windows.h>

#include <cstdint>
#include <string>

#include "popup_process.h"
#include "window_util.h"

namespace {

using flutter::EncodableMap;
using flutter::EncodableValue;

std::wstring Widen(const std::string& text) {
  if (text.empty()) {
    return std::wstring();
  }
  int size = MultiByteToWideChar(CP_UTF8, 0, text.data(),
                                 static_cast<int>(text.size()), nullptr, 0);
  std::wstring out(size, L'\0');
  MultiByteToWideChar(CP_UTF8, 0, text.data(), static_cast<int>(text.size()),
                      out.data(), size);
  return out;
}

std::string RectText(const RECT& rect) {
  return std::to_string(rect.left) + "," + std::to_string(rect.top) + "," +
         std::to_string(rect.right) + "," + std::to_string(rect.bottom);
}

std::string HandleText(HANDLE handle) {
  return std::to_string(reinterpret_cast<uintptr_t>(handle));
}

int NextSerial() {
  static int serial = 0;
  return ++serial;
}

}  // namespace

PopupProxy::PopupProxy(Options options)
    : options_(std::move(options)), serial_(NextSerial()), bounds_(options_.bounds) {}

PopupProxy::~PopupProxy() {
  // Ask the popup to quit and close its command pipe: it exits on either.
  // The reader thread runs on until the process ends and the pipe closes, so
  // this never waits for the popup's engine to shut down.
  Write("quit");
  if (to_popup_) {
    CloseHandle(to_popup_);
    to_popup_ = nullptr;
  }
  if (reader_) {
    reader_->Detach();
  }
  if (process_) {
    CloseHandle(process_);
  }
}

bool PopupProxy::Start(bool content_protection, HANDLE job,
                       std::shared_ptr<PopupInbox> inbox, HWND notify,
                       UINT notify_message) {
  SECURITY_ATTRIBUTES inherit{sizeof(SECURITY_ATTRIBUTES), nullptr, TRUE};
  HANDLE popup_in = nullptr;    // popup reads commands
  HANDLE popup_out = nullptr;   // popup writes events
  HANDLE from_popup = nullptr;  // we read events
  if (!CreatePipe(&popup_in, &to_popup_, &inherit, 1 << 20)) {
    return false;
  }
  if (!CreatePipe(&from_popup, &popup_out, &inherit, 1 << 20)) {
    CloseHandle(popup_in);
    CloseHandle(to_popup_);
    to_popup_ = nullptr;
    return false;
  }
  // Only the popup's ends are inherited.
  SetHandleInformation(to_popup_, HANDLE_FLAG_INHERIT, 0);
  SetHandleInformation(from_popup, HANDLE_FLAG_INHERIT, 0);

  wchar_t exe[MAX_PATH];
  GetModuleFileName(nullptr, exe, MAX_PATH);
  std::string args = std::string(kPopupFlag) + options_.id +
                     " --entrypoint=" + options_.entrypoint +
                     " --bounds=" + RectText(options_.bounds) +
                     " --focusable=" + (options_.focusable ? "1" : "0") +
                     " --click-through=" + (options_.click_through ? "1" : "0") +
                     " --protect=" + (content_protection ? "1" : "0") +
                     " --pipe-in=" + HandleText(popup_in) +
                     " --pipe-out=" + HandleText(popup_out);
  std::wstring command_line = L"\"" + std::wstring(exe) + L"\" " + Widen(args);

  SIZE_T size = 0;
  InitializeProcThreadAttributeList(nullptr, 1, 0, &size);
  std::vector<char> attributes_buffer(size);
  auto attributes =
      reinterpret_cast<LPPROC_THREAD_ATTRIBUTE_LIST>(attributes_buffer.data());
  HANDLE inherited[] = {popup_in, popup_out};
  bool ok = InitializeProcThreadAttributeList(attributes, 1, 0, &size) &&
            UpdateProcThreadAttribute(attributes, 0, PROC_THREAD_ATTRIBUTE_HANDLE_LIST,
                                      inherited, sizeof(inherited), nullptr, nullptr);
  PROCESS_INFORMATION info{};
  if (ok) {
    STARTUPINFOEX startup{};
    startup.StartupInfo.cb = sizeof(startup);
    startup.lpAttributeList = attributes;
    ok = CreateProcess(exe, command_line.data(), nullptr, nullptr, TRUE,
                       EXTENDED_STARTUPINFO_PRESENT | CREATE_SUSPENDED, nullptr,
                       nullptr, &startup.StartupInfo, &info) != 0;
    DeleteProcThreadAttributeList(attributes);
  }
  CloseHandle(popup_in);
  CloseHandle(popup_out);
  if (!ok) {
    CloseHandle(from_popup);
    CloseHandle(to_popup_);
    to_popup_ = nullptr;
    return false;
  }
  // Popups die with the main process, even when it crashes.
  if (job) {
    AssignProcessToJobObject(job, info.hProcess);
  }
  ResumeThread(info.hThread);
  CloseHandle(info.hThread);
  process_ = info.hProcess;
  process_id_ = info.dwProcessId;

  const std::string id = options_.id;
  const int serial = serial_;
  auto push = [inbox, notify, notify_message, id, serial](std::string line) {
    {
      std::lock_guard<std::mutex> lock(inbox->mutex);
      inbox->entries.push_back({id, serial, std::move(line)});
    }
    PostMessage(notify, notify_message, 0, 0);
  };
  reader_ = std::make_unique<popup_ipc::LineReader>(
      from_popup, push, [push]() { push(std::string()); });
  return true;
}

void PopupProxy::Write(const std::string& command, const std::string& payload) {
  if (to_popup_ && !popup_ipc::WriteFrame(to_popup_, command, payload)) {
    CloseHandle(to_popup_);
    to_popup_ = nullptr;
  }
}

void PopupProxy::SetBounds(const RECT& bounds) {
  bounds_ = bounds;
  Write("bounds", RectText(bounds));
}

void PopupProxy::Show(bool activate) {
  if (activate && process_id_) {
    // We may hold the foreground right (a hotkey, a click on our window):
    // let the popup process take it.
    AllowSetForegroundWindow(process_id_);
  }
  Write("show", activate ? "1" : "0");
}

void PopupProxy::Hide() {
  Write("hide");
}

void PopupProxy::SetClickThrough(bool enabled) {
  Write("click", enabled ? "1" : "0");
}

void PopupProxy::SetHitRegions(const std::optional<std::vector<RECT>>& regions) {
  if (!regions) {
    Write("regions", "none");
    return;
  }
  std::string text;
  for (const RECT& rect : *regions) {
    if (!text.empty()) {
      text += ';';
    }
    text += RectText(rect);
  }
  Write("regions", text);
}

void PopupProxy::Send(const std::string& message) {
  Write("send", message);
}

void PopupProxy::SetContentProtection(bool enabled) {
  Write("protect", enabled ? "1" : "0");
}

EncodableMap PopupProxy::Info() const {
  RECT rect = bounds_;
  bool visible = false;
  bool focused = false;
  double scale;
  if (hwnd_ && IsWindow(hwnd_)) {
    GetWindowRect(hwnd_, &rect);
    visible = IsWindowVisible(hwnd_) != 0;
    focused = GetForegroundWindow() == hwnd_;
    scale = ScaleFor(hwnd_);
  } else {
    // The popup process has not reported its window yet.
    scale = FlutterDesktopGetDpiForMonitor(
                MonitorFromRect(&bounds_, MONITOR_DEFAULTTONEAREST)) /
            96.0;
  }
  return EncodableMap{
      {EncodableValue("visible"), EncodableValue(visible)},
      {EncodableValue("focused"), EncodableValue(focused)},
      {EncodableValue("x"), EncodableValue(static_cast<int>(rect.left))},
      {EncodableValue("y"), EncodableValue(static_cast<int>(rect.top))},
      {EncodableValue("width"), EncodableValue(static_cast<int>(rect.right - rect.left))},
      {EncodableValue("height"), EncodableValue(static_cast<int>(rect.bottom - rect.top))},
      {EncodableValue("scale"), EncodableValue(scale)},
  };
}
