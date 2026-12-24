#include "dive_shell.h"

#include <dwmapi.h>
#include <flutter/method_result_functions.h>
#include <flutter/standard_method_codec.h>
#include <flutter_windows.h>
#include <shellapi.h>
#include <shobjidl.h>
#include <wincrypt.h>
#include <windowsx.h>
#include <wrl/client.h>
#include <wrl/implements.h>

#include <algorithm>
#include <cmath>

#include "resource.h"
#include "utils.h"
#include "window_util.h"

#include <commctrl.h>

#pragma comment(lib, "comctl32.lib")
#pragma comment(lib, "crypt32.lib")

namespace {

using flutter::EncodableList;
using flutter::EncodableMap;
using flutter::EncodableValue;

constexpr UINT kTrayMessage = WM_APP + 1;
constexpr UINT kQuitMessage = WM_APP + 2;
int g_exit_code = 0;
constexpr UINT kTaskMessage = WM_APP + 3;
constexpr UINT kPopupIoMessage = WM_APP + 5;
constexpr UINT kTrayMenuBase = 1000;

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

const EncodableValue* Find(const EncodableMap& map, const char* key) {
  auto it = map.find(EncodableValue(key));
  return it == map.end() ? nullptr : &it->second;
}

std::string GetString(const EncodableMap& map, const char* key,
                      const std::string& fallback = std::string()) {
  const EncodableValue* value = Find(map, key);
  if (value) {
    if (auto text = std::get_if<std::string>(value)) {
      return *text;
    }
  }
  return fallback;
}

double GetNumber(const EncodableMap& map, const char* key, double fallback) {
  const EncodableValue* value = Find(map, key);
  if (!value) {
    return fallback;
  }
  if (auto v = std::get_if<int32_t>(value)) {
    return static_cast<double>(*v);
  }
  if (auto v = std::get_if<int64_t>(value)) {
    return static_cast<double>(*v);
  }
  if (auto v = std::get_if<double>(value)) {
    return *v;
  }
  return fallback;
}

int GetInt(const EncodableMap& map, const char* key, int fallback) {
  return static_cast<int>(std::lround(GetNumber(map, key, fallback)));
}

bool GetBool(const EncodableMap& map, const char* key, bool fallback) {
  const EncodableValue* value = Find(map, key);
  if (value) {
    if (auto v = std::get_if<bool>(value)) {
      return *v;
    }
  }
  return fallback;
}

RECT GetRect(const EncodableMap& map) {
  RECT rect;
  rect.left = GetInt(map, "x", 0);
  rect.top = GetInt(map, "y", 0);
  rect.right = rect.left + std::max(1, GetInt(map, "width", 1));
  rect.bottom = rect.top + std::max(1, GetInt(map, "height", 1));
  return rect;
}

// Binds DPAPI ciphertext to this app as well as to the Windows user.
constexpr char kSecretEntropy[] = "iCodeDive.providerApiKey.v1";

// Encrypts (protect=true) or decrypts |input| with DPAPI for the current user.
std::optional<std::vector<uint8_t>> Dpapi(const std::vector<uint8_t>& input, bool protect) {
  DATA_BLOB in{static_cast<DWORD>(input.size()), const_cast<BYTE*>(input.data())};
  DATA_BLOB entropy{static_cast<DWORD>(sizeof(kSecretEntropy) - 1),
                    reinterpret_cast<BYTE*>(const_cast<char*>(kSecretEntropy))};
  DATA_BLOB out{};
  const BOOL ok =
      protect ? CryptProtectData(&in, L"iCode Dive", &entropy, nullptr, nullptr,
                                 CRYPTPROTECT_UI_FORBIDDEN, &out)
              : CryptUnprotectData(&in, nullptr, &entropy, nullptr, nullptr,
                                   CRYPTPROTECT_UI_FORBIDDEN, &out);
  if (!ok) {
    return std::nullopt;
  }
  std::vector<uint8_t> result(out.pbData, out.pbData + out.cbData);
  SecureZeroMemory(out.pbData, out.cbData);
  LocalFree(out.pbData);
  return result;
}

// Shows a modal Save As dialog owned by |owner| (port of Electron's
// dialog.showSaveDialog). Args: title, defaultPath, filterName and extensions
// (without dots). Returns the chosen path, or null when canceled.
EncodableValue SaveFileDialog(HWND owner, const EncodableMap& args) {
  Microsoft::WRL::ComPtr<IFileSaveDialog> dialog;
  if (FAILED(CoCreateInstance(CLSID_FileSaveDialog, nullptr, CLSCTX_INPROC_SERVER,
                              IID_PPV_ARGS(&dialog)))) {
    return EncodableValue();
  }
  FILEOPENDIALOGOPTIONS options = 0;
  if (SUCCEEDED(dialog->GetOptions(&options))) {
    dialog->SetOptions(options | FOS_OVERWRITEPROMPT | FOS_FORCEFILESYSTEM |
                       FOS_PATHMUSTEXIST | FOS_NOREADONLYRETURN);
  }
  const std::wstring title = Widen(GetString(args, "title"));
  if (!title.empty()) {
    dialog->SetTitle(title.c_str());
  }

  std::wstring patterns;
  std::wstring default_extension;
  if (const EncodableValue* raw = Find(args, "extensions")) {
    if (const auto* list = std::get_if<EncodableList>(raw)) {
      for (const EncodableValue& item : *list) {
        const auto* extension = std::get_if<std::string>(&item);
        if (!extension || extension->empty()) {
          continue;
        }
        if (default_extension.empty()) {
          default_extension = Widen(*extension);
        }
        patterns += (patterns.empty() ? L"*." : L";*.") + Widen(*extension);
      }
    }
  }
  const std::wstring filter_name = Widen(GetString(args, "filterName", "Files"));
  if (!patterns.empty()) {
    const COMDLG_FILTERSPEC spec{filter_name.c_str(), patterns.c_str()};
    dialog->SetFileTypes(1, &spec);
    dialog->SetDefaultExtension(default_extension.c_str());
  }

  const std::wstring default_path = Widen(GetString(args, "defaultPath"));
  const size_t slash = default_path.find_last_of(L"\\/");
  const std::wstring folder =
      slash == std::wstring::npos ? std::wstring() : default_path.substr(0, slash);
  const std::wstring name =
      slash == std::wstring::npos ? default_path : default_path.substr(slash + 1);
  if (!folder.empty()) {
    Microsoft::WRL::ComPtr<IShellItem> folder_item;
    if (SUCCEEDED(SHCreateItemFromParsingName(folder.c_str(), nullptr,
                                              IID_PPV_ARGS(&folder_item)))) {
      dialog->SetFolder(folder_item.Get());
    }
  }
  if (!name.empty()) {
    dialog->SetFileName(name.c_str());
  }

  if (FAILED(dialog->Show(owner))) {
    return EncodableValue();  // Canceled (or the dialog failed to open).
  }
  Microsoft::WRL::ComPtr<IShellItem> item;
  if (FAILED(dialog->GetResult(&item))) {
    return EncodableValue();
  }
  PWSTR path = nullptr;
  if (FAILED(item->GetDisplayName(SIGDN_FILESYSPATH, &path)) || !path) {
    return EncodableValue();
  }
  std::string utf8 = Utf8FromUtf16(path);
  CoTaskMemFree(path);
  return utf8.empty() ? EncodableValue() : EncodableValue(utf8);
}

// Brings a file dialog to the front once: it is opened from the Dive Bar, which
// lives in another process, so Windows would leave it behind the active window.
class DialogForegrounder
    : public Microsoft::WRL::RuntimeClass<
          Microsoft::WRL::RuntimeClassFlags<Microsoft::WRL::ClassicCom>, IFileDialogEvents> {
 public:
  IFACEMETHODIMP OnFolderChange(IFileDialog* dialog) override {
    if (done_) {
      return S_OK;
    }
    Microsoft::WRL::ComPtr<IOleWindow> window;
    HWND hwnd = nullptr;
    if (SUCCEEDED(dialog->QueryInterface(IID_PPV_ARGS(&window))) &&
        SUCCEEDED(window->GetWindow(&hwnd)) && hwnd) {
      done_ = true;
      ForceForeground(hwnd);
    }
    return S_OK;
  }
  IFACEMETHODIMP OnFileOk(IFileDialog*) override { return S_OK; }
  IFACEMETHODIMP OnFolderChanging(IFileDialog*, IShellItem*) override { return S_OK; }
  IFACEMETHODIMP OnSelectionChange(IFileDialog*) override { return S_OK; }
  IFACEMETHODIMP OnShareViolation(IFileDialog*, IShellItem*,
                                  FDE_SHAREVIOLATION_RESPONSE*) override {
    return S_OK;
  }
  IFACEMETHODIMP OnTypeChange(IFileDialog*) override { return S_OK; }
  IFACEMETHODIMP OnOverwrite(IFileDialog*, IShellItem*, FDE_OVERWRITE_RESPONSE*) override {
    return S_OK;
  }

 private:
  bool done_ = false;
};

// Shows the folder picker (port of Electron's dialog.showOpenDialog with
// openDirectory). Args: title. Returns the chosen path, or null when canceled.
EncodableValue ChooseFolderDialog(HWND owner, const EncodableMap& args) {
  Microsoft::WRL::ComPtr<IFileOpenDialog> dialog;
  if (FAILED(CoCreateInstance(CLSID_FileOpenDialog, nullptr, CLSCTX_INPROC_SERVER,
                              IID_PPV_ARGS(&dialog)))) {
    return EncodableValue();
  }
  FILEOPENDIALOGOPTIONS options = 0;
  if (FAILED(dialog->GetOptions(&options)) ||
      FAILED(dialog->SetOptions(options | FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM |
                                FOS_PATHMUSTEXIST))) {
    return EncodableValue();
  }
  const std::wstring title = Widen(GetString(args, "title"));
  if (!title.empty()) {
    dialog->SetTitle(title.c_str());
  }
  DWORD cookie = 0;
  const auto events = Microsoft::WRL::Make<DialogForegrounder>();
  const bool advised = events && SUCCEEDED(dialog->Advise(events.Get(), &cookie));
  const HRESULT shown = dialog->Show(owner);
  if (advised) {
    dialog->Unadvise(cookie);
  }
  Microsoft::WRL::ComPtr<IShellItem> item;
  if (FAILED(shown) || FAILED(dialog->GetResult(&item))) {
    return EncodableValue();
  }
  PWSTR path = nullptr;
  if (FAILED(item->GetDisplayName(SIGDN_FILESYSPATH, &path)) || !path) {
    return EncodableValue();
  }
  std::string utf8 = Utf8FromUtf16(path);
  CoTaskMemFree(path);
  return utf8.empty() ? EncodableValue() : EncodableValue(utf8);
}

// Sizing border of a resizable window at the window's DPI.
int FrameThickness(HWND hwnd) {
  const UINT dpi = GetDpiForWindow(hwnd);
  return GetSystemMetricsForDpi(SM_CYFRAME, dpi) +
         GetSystemMetricsForDpi(SM_CXPADDEDBORDER, dpi);
}

bool IsResizable(HWND hwnd) {
  return (GetWindowLong(hwnd, GWL_STYLE) & WS_THICKFRAME) != 0;
}

// The Flutter view covers the whole client area, which now includes the band
// where the top sizing border used to be. Let that band through to the main
// window so it can report HTTOP.
LRESULT CALLBACK ViewSubclassProc(HWND hwnd, UINT message, WPARAM wparam, LPARAM lparam,
                                  UINT_PTR, DWORD_PTR) {
  if (message == WM_NCHITTEST) {
    HWND parent = GetParent(hwnd);
    if (parent && IsResizable(parent) && !IsZoomed(parent)) {
      RECT window;
      GetWindowRect(parent, &window);
      if (GET_Y_LPARAM(lparam) < window.top + FrameThickness(parent)) {
        return HTTRANSPARENT;
      }
    }
  }
  return DefSubclassProc(hwnd, message, wparam, lparam);
}

}  // namespace

// ---------------------------------------------------------------------------
// DiveShell

DiveShell::DiveShell(flutter::FlutterViewController* controller, HWND main_window)
    : main_window_(main_window) {
  channel_ = std::make_unique<flutter::MethodChannel<EncodableValue>>(
      controller->engine()->messenger(), "dive/shell",
      &flutter::StandardMethodCodec::GetInstance());
  channel_->SetMethodCallHandler(
      [this](const flutter::MethodCall<EncodableValue>& call,
             std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {
        const auto* map_arg = std::get_if<EncodableMap>(call.arguments());
        EncodableMap args = map_arg ? *map_arg : EncodableMap();
        std::string method = call.method_name();
        std::shared_ptr<flutter::MethodResult<EncodableValue>> shared(std::move(result));
        tasks_.push_back([this, method, args, shared]() {
          HandleCall(method, args,
                     std::make_unique<flutter::MethodResultFunctions<EncodableValue>>(
                         [shared](const EncodableValue* value) {
                           shared->Success(value ? *value : EncodableValue());
                         },
                         [shared](const std::string& code, const std::string& message,
                                  const EncodableValue* details) {
                           shared->Error(code, message, details ? *details : EncodableValue());
                         },
                         [shared]() { shared->NotImplemented(); }));
        });
        PostMessage(main_window_, kTaskMessage, 0, 0);
      });
  taskbar_created_message_ = RegisterWindowMessage(L"TaskbarCreated");

  popup_job_ = CreateJobObject(nullptr, nullptr);
  if (popup_job_) {
    JOBOBJECT_EXTENDED_LIMIT_INFORMATION limits{};
    limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
    SetInformationJobObject(popup_job_, JobObjectExtendedLimitInformation, &limits,
                            sizeof(limits));
  }

  // Frameless: the caption is dropped in WM_NCCALCSIZE; the sizing borders,
  // snap, shadow and rounded corners stay.
  if (HWND view = controller->view()->GetNativeWindow()) {
    SetWindowSubclass(view, ViewSubclassProc, 1, 0);
  }
}

void DiveShell::Start() {
  // Recompute the frame now that HandleMainMessage is reachable.
  SetWindowPos(main_window_, nullptr, 0, 0, 0, 0,
               SWP_FRAMECHANGED | SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE);
}

DiveShell::~DiveShell() {
  for (int id : hotkeys_) {
    UnregisterHotKey(main_window_, id);
  }
  RemoveTray();
  popups_.clear();
  channel_ = nullptr;
  if (popup_job_) {
    CloseHandle(popup_job_);
  }
}

// static
int DiveShell::ExitCode() {
  return g_exit_code;
}

UINT DiveShell::SecondInstanceMessage() {
  static UINT message = RegisterWindowMessage(L"iCodeDive.SecondInstance");
  return message;
}

void DiveShell::Emit(EncodableMap event) {
  if (channel_) {
    channel_->InvokeMethod("event", std::make_unique<EncodableValue>(std::move(event)));
  }
}

void DiveShell::DrainPopupInbox() {
  std::deque<PopupInbox::Entry> entries;
  {
    std::lock_guard<std::mutex> lock(popup_inbox_->mutex);
    entries.swap(popup_inbox_->entries);
  }
  for (PopupInbox::Entry& entry : entries) {
    auto it = popups_.find(entry.id);
    // Ignore what a popup that was destroyed or replaced still had to say.
    if (it == popups_.end() || it->second->serial() != entry.serial) {
      continue;
    }
    PopupProxy* popup = it->second.get();
    if (entry.line.empty()) {
      // The popup process ended on its own (crash or failed start).
      popups_.erase(it);
      Emit(EncodableMap{{EncodableValue("type"), EncodableValue("popupExited")},
                        {EncodableValue("id"), EncodableValue(entry.id)}});
      continue;
    }
    std::string command;
    std::string payload;
    popup_ipc::Decode(entry.line, &command, &payload);
    if (command == "hwnd") {
      try {
        popup->set_hwnd(reinterpret_cast<HWND>(
            static_cast<uintptr_t>(std::stoull(payload))));
      } catch (...) {
      }
    } else if (command == "message") {
      Emit(EncodableMap{{EncodableValue("type"), EncodableValue("popupMessage")},
                        {EncodableValue("id"), EncodableValue(entry.id)},
                        {EncodableValue("message"), EncodableValue(payload)}});
    } else if (command == "focus") {
      Emit(EncodableMap{{EncodableValue("type"), EncodableValue("popupFocus")},
                        {EncodableValue("id"), EncodableValue(entry.id)},
                        {EncodableValue("focused"), EncodableValue(payload == "1")}});
    } else if (command == "moved") {
      Emit(EncodableMap{{EncodableValue("type"), EncodableValue("popupMoved")},
                        {EncodableValue("id"), EncodableValue(entry.id)}});
    }
  }
}

PopupProxy* DiveShell::FindPopup(const EncodableMap& args) {
  auto it = popups_.find(GetString(args, "id"));
  return it == popups_.end() ? nullptr : it->second.get();
}

void DiveShell::ApplyContentProtection() {
  ApplyDisplayAffinity(main_window_, content_protection_);
  for (auto& [id, popup] : popups_) {
    popup->SetContentProtection(content_protection_);
  }
}

void DiveShell::RunTasks() {
  while (!tasks_.empty()) {
    std::function<void()> task = std::move(tasks_.front());
    tasks_.pop_front();
    task();
  }
}

void DiveShell::HandleCall(
    const std::string& method, const EncodableMap& args,
    std::unique_ptr<flutter::MethodResult<EncodableValue>> result) {

  if (method == "popup.create") {
    const std::string id = GetString(args, "id");
    if (id.empty() || popups_.count(id)) {
      result->Success(EncodableValue(popups_.count(id) > 0));
      return;
    }
    PopupProxy::Options options;
    options.id = id;
    options.entrypoint = GetString(args, "entrypoint", "main");
    options.bounds = GetRect(args);
    options.focusable = GetBool(args, "focusable", true);
    options.click_through = GetBool(args, "clickThrough", false);
    auto popup = std::make_unique<PopupProxy>(options);
    if (!popup->Start(content_protection_, popup_job_, popup_inbox_, main_window_,
                      kPopupIoMessage)) {
      result->Success(EncodableValue(false));
      return;
    }
    popups_[id] = std::move(popup);
    result->Success(EncodableValue(true));
    return;
  }
  if (method.rfind("popup.", 0) == 0) {
    PopupProxy* popup = FindPopup(args);
    if (!popup) {
      result->Success(EncodableValue(false));
      return;
    }
    if (method == "popup.setBounds") {
      popup->SetBounds(GetRect(args));
    } else if (method == "popup.show") {
      popup->Show(GetBool(args, "activate", false));
    } else if (method == "popup.hide") {
      popup->Hide();
    } else if (method == "popup.destroy") {
      popups_.erase(GetString(args, "id"));
    } else if (method == "popup.setClickThrough") {
      popup->SetClickThrough(GetBool(args, "enabled", false));
    } else if (method == "popup.setHitRegions") {
      const EncodableValue* raw = Find(args, "rects");
      if (const auto* list = raw ? std::get_if<EncodableList>(raw) : nullptr) {
        std::vector<RECT> rects;
        for (const EncodableValue& item : *list) {
          if (const auto* r = std::get_if<EncodableMap>(&item)) {
            rects.push_back(GetRect(*r));
          }
        }
        popup->SetHitRegions(std::move(rects));
      } else {
        popup->SetHitRegions(std::nullopt);
      }
    } else if (method == "popup.send") {
      popup->Send(GetString(args, "message"));
    } else if (method == "popup.info") {
      result->Success(EncodableValue(popup->Info()));
      return;
    } else {
      result->NotImplemented();
      return;
    }
    result->Success(EncodableValue(true));
    return;
  }

  if (method == "main.show") {
    if (IsIconic(main_window_)) {
      ShowWindow(main_window_, SW_RESTORE);
    } else {
      ShowWindow(main_window_, SW_SHOW);
    }
    if (GetBool(args, "activate", true)) {
      ForceForeground(main_window_);
    }
    result->Success(EncodableValue(true));
  } else if (method == "main.hide") {
    ShowWindow(main_window_, SW_HIDE);
    result->Success(EncodableValue(true));
  } else if (method == "main.flash") {
    FLASHWINFO info{};
    info.cbSize = sizeof(info);
    info.hwnd = main_window_;
    info.dwFlags = GetBool(args, "enabled", false) ? (FLASHW_ALL | FLASHW_TIMERNOFG)
                                                   : FLASHW_STOP;
    FlashWindowEx(&info);
    result->Success(EncodableValue(true));
  } else if (method == "main.info") {
    result->Success(EncodableValue(EncodableMap{
        {EncodableValue("visible"), EncodableValue(IsWindowVisible(main_window_) != 0)},
        {EncodableValue("focused"), EncodableValue(GetForegroundWindow() == main_window_)},
        {EncodableValue("minimized"), EncodableValue(IsIconic(main_window_) != 0)},
        {EncodableValue("maximized"), EncodableValue(IsZoomed(main_window_) != 0)},
    }));
  } else if (method == "main.minimize") {
    ShowWindow(main_window_, SW_MINIMIZE);
    result->Success(EncodableValue(true));
  } else if (method == "main.toggleMaximize") {
    if (IsResizable(main_window_)) {
      ShowWindow(main_window_, IsZoomed(main_window_) ? SW_RESTORE : SW_MAXIMIZE);
    }
    result->Success(EncodableValue(true));
  } else if (method == "main.close") {
    PostMessage(main_window_, WM_CLOSE, 0, 0);
    result->Success(EncodableValue(true));
  } else if (method == "main.startDrag") {
    // Hands the pressed mouse button to the system's move loop, like a click
    // on a native caption (snap and Aero Shake included).
    ReleaseCapture();
    SendMessage(main_window_, WM_NCLBUTTONDOWN, HTCAPTION, 0);
    result->Success(EncodableValue(true));
  } else if (method == "main.layout") {
    ApplyLayout(args);
    result->Success(EncodableValue(true));
  } else if (method == "secret.protect" || method == "secret.unprotect") {
    const EncodableValue* raw = Find(args, "data");
    const auto* bytes = raw ? std::get_if<std::vector<uint8_t>>(raw) : nullptr;
    if (!bytes) {
      result->Error("invalid_args", "data must be bytes");
      return;
    }
    std::optional<std::vector<uint8_t>> out = Dpapi(*bytes, method == "secret.protect");
    if (!out) {
      result->Error("dpapi_failed", "OS secure storage is not available");
      return;
    }
    result->Success(EncodableValue(std::move(*out)));
  } else if (method == "audio.play") {
    const EncodableValue* raw = Find(args, "data");
    const auto* bytes = raw ? std::get_if<std::vector<uint8_t>>(raw) : nullptr;
    if (!bytes) {
      result->Error("invalid_args", "data must be bytes");
      return;
    }
    result->Success(EncodableValue(audio_.Play(*bytes, GetInt(args, "sampleRate", 24000))));
  } else if (method == "audio.stop") {
    audio_.Stop();
    result->Success(EncodableValue(true));
  } else if (method == "shell.openUrl") {
    // The Dart side only passes https URLs on its allowlist.
    const std::wstring url = Widen(GetString(args, "url"));
    const bool ok = url.rfind(L"https://", 0) == 0 &&
                    reinterpret_cast<INT_PTR>(ShellExecute(nullptr, L"open", url.c_str(),
                                                           nullptr, nullptr, SW_SHOWNORMAL)) > 32;
    result->Success(EncodableValue(ok));
  } else if (method == "dialog.saveFile") {
    result->Success(SaveFileDialog(main_window_, args));
  } else if (method == "dialog.chooseFolder") {
    // Usually asked from the Dive Bar while the main window is in the tray.
    result->Success(
        ChooseFolderDialog(IsWindowVisible(main_window_) ? main_window_ : nullptr, args));
  } else if (method == "main.setCloseToTray") {
    close_to_tray_ = GetBool(args, "enabled", false);
    result->Success(EncodableValue(true));
  } else if (method == "shell.displays") {
    EncodableList displays;
    EnumDisplayMonitors(
        nullptr, nullptr,
        [](HMONITOR monitor, HDC, LPRECT, LPARAM data) -> BOOL {
          auto list = reinterpret_cast<EncodableList*>(data);
          MONITORINFO info{};
          info.cbSize = sizeof(info);
          if (!GetMonitorInfo(monitor, &info)) {
            return TRUE;
          }
          const RECT& b = info.rcMonitor;
          const RECT& w = info.rcWork;
          list->push_back(EncodableValue(EncodableMap{
              {EncodableValue("x"), EncodableValue(static_cast<int>(b.left))},
              {EncodableValue("y"), EncodableValue(static_cast<int>(b.top))},
              {EncodableValue("width"), EncodableValue(static_cast<int>(b.right - b.left))},
              {EncodableValue("height"), EncodableValue(static_cast<int>(b.bottom - b.top))},
              {EncodableValue("workX"), EncodableValue(static_cast<int>(w.left))},
              {EncodableValue("workY"), EncodableValue(static_cast<int>(w.top))},
              {EncodableValue("workWidth"), EncodableValue(static_cast<int>(w.right - w.left))},
              {EncodableValue("workHeight"), EncodableValue(static_cast<int>(w.bottom - w.top))},
              {EncodableValue("scale"),
               EncodableValue(FlutterDesktopGetDpiForMonitor(monitor) / 96.0)},
              {EncodableValue("primary"),
               EncodableValue((info.dwFlags & MONITORINFOF_PRIMARY) != 0)},
          }));
          return TRUE;
        },
        reinterpret_cast<LPARAM>(&displays));
    result->Success(EncodableValue(displays));
  } else if (method == "shell.contentProtection") {
    content_protection_ = GetBool(args, "enabled", true);
    ApplyContentProtection();
    result->Success(EncodableValue(true));
  } else if (method == "shell.tray") {
    SetTray(args);
    result->Success(EncodableValue(tray_added_));
  } else if (method == "shell.balloon") {
    if (tray_added_) {
      NOTIFYICONDATA data = tray_;
      data.uFlags = NIF_INFO;
      data.dwInfoFlags = NIIF_INFO;
      wcsncpy_s(data.szInfoTitle, Widen(GetString(args, "title")).c_str(), _TRUNCATE);
      wcsncpy_s(data.szInfo, Widen(GetString(args, "content")).c_str(), _TRUNCATE);
      Shell_NotifyIcon(NIM_MODIFY, &data);
    }
    result->Success(EncodableValue(tray_added_));
  } else if (method == "shell.hotkey") {
    const int id = GetInt(args, "id", 1);
    const UINT modifiers = static_cast<UINT>(GetInt(args, "modifiers", 0)) | MOD_NOREPEAT;
    const UINT key = static_cast<UINT>(GetInt(args, "key", 0));
    const bool ok = RegisterHotKey(main_window_, id, modifiers, key) != 0;
    if (ok) {
      hotkeys_.push_back(id);
    }
    result->Success(EncodableValue(ok));
  } else if (method == "shell.quit") {
    g_exit_code = GetInt(args, "exitCode", 0);
    close_to_tray_ = false;
    PostMessage(main_window_, kQuitMessage, 0, 0);
    result->Success(EncodableValue(true));
  } else {
    result->NotImplemented();
  }
}

void DiveShell::ApplyLayout(const EncodableMap& args) {
  const bool resizable = GetBool(args, "resizable", true);
  LONG style = GetWindowLong(main_window_, GWL_STYLE);
  if (resizable) {
    style |= WS_THICKFRAME | WS_MAXIMIZEBOX | WS_MINIMIZEBOX;
  } else {
    style &= ~(WS_THICKFRAME | WS_MAXIMIZEBOX | WS_MINIMIZEBOX);
  }
  if (!resizable && IsZoomed(main_window_)) {
    ShowWindow(main_window_, SW_RESTORE);
  }
  SetWindowLong(main_window_, GWL_STYLE, style);
  min_width_ = GetInt(args, "minWidth", resizable ? 840 : 0);
  min_height_ = GetInt(args, "minHeight", resizable ? 600 : 0);

  const double scale = ScaleFor(main_window_);
  const int width = static_cast<int>(GetNumber(args, "width", 1080) * scale);
  const int height = static_cast<int>(GetNumber(args, "height", 800) * scale);
  // Center on the monitor the window is on (the primary one at first).
  MONITORINFO info{};
  info.cbSize = sizeof(info);
  GetMonitorInfo(MonitorFromWindow(main_window_, MONITOR_DEFAULTTOPRIMARY), &info);
  const RECT& work = info.rcWork;
  const int x = work.left + std::max(0, static_cast<int>((work.right - work.left - width) / 2));
  const int y = work.top + std::max(0, static_cast<int>((work.bottom - work.top - height) / 2));
  SetWindowPos(main_window_, nullptr, x, y, width, height,
               SWP_FRAMECHANGED | SWP_NOZORDER | SWP_NOACTIVATE);
}

void DiveShell::EmitMaximized() {
  const bool maximized = IsZoomed(main_window_) != 0;
  if (maximized == last_maximized_) {
    return;
  }
  last_maximized_ = maximized;
  Emit(EncodableMap{{EncodableValue("type"), EncodableValue("mainMaximized")},
                    {EncodableValue("maximized"), EncodableValue(maximized)}});
}

std::optional<LRESULT> DiveShell::HandleFrameMessage(HWND hwnd, UINT message, WPARAM wparam,
                                                     LPARAM lparam) {
  switch (message) {
    case WM_NCCALCSIZE: {
      if (!wparam) {
        return std::nullopt;
      }
      auto* params = reinterpret_cast<NCCALCSIZE_PARAMS*>(lparam);
      const LONG top = params->rgrc[0].top;
      const LRESULT result = DefWindowProc(hwnd, message, wparam, lparam);
      if (result != 0) {
        return result;
      }
      // Keep the side and bottom borders; drop the caption. A maximized window
      // hangs its frame off screen, so keep that much at the top too.
      params->rgrc[0].top = top + (IsZoomed(hwnd) ? FrameThickness(hwnd) : 0);
      return 0;
    }
    case WM_NCHITTEST: {
      const LRESULT hit = DefWindowProc(hwnd, message, wparam, lparam);
      if (hit != HTCLIENT || !IsResizable(hwnd) || IsZoomed(hwnd)) {
        return hit;
      }
      RECT window;
      GetWindowRect(hwnd, &window);
      const int x = GET_X_LPARAM(lparam);
      const int y = GET_Y_LPARAM(lparam);
      const int border = FrameThickness(hwnd);
      if (y < window.top + border) {
        if (x < window.left + border * 2) return HTTOPLEFT;
        if (x >= window.right - border * 2) return HTTOPRIGHT;
        return HTTOP;
      }
      return hit;
    }
    case WM_GETMINMAXINFO: {
      auto* info = reinterpret_cast<MINMAXINFO*>(lparam);
      const double scale = ScaleFor(hwnd);
      info->ptMinTrackSize.x = static_cast<LONG>(min_width_ * scale);
      info->ptMinTrackSize.y = static_cast<LONG>(min_height_ * scale);
      return 0;
    }
    case WM_SIZE:
      EmitMaximized();
      return std::nullopt;
  }
  return std::nullopt;
}

void DiveShell::SetTray(const EncodableMap& args) {
  tray_items_.clear();
  const EncodableValue* raw = Find(args, "items");
  if (const auto* list = raw ? std::get_if<EncodableList>(raw) : nullptr) {
    for (const EncodableValue& item : *list) {
      const auto* entry = std::get_if<EncodableMap>(&item);
      if (!entry) {
        continue;
      }
      TrayItem tray_item;
      tray_item.id = GetString(*entry, "id");
      tray_item.label = Widen(GetString(*entry, "label"));
      tray_item.enabled = GetBool(*entry, "enabled", true);
      tray_item.separator = GetBool(*entry, "separator", false);
      tray_items_.push_back(std::move(tray_item));
    }
  }
  const std::wstring tooltip = Widen(GetString(args, "tooltip", "iCode Dive"));
  if (!tray_added_) {
    tray_ = NOTIFYICONDATA{};
    tray_.cbSize = sizeof(tray_);
    tray_.hWnd = main_window_;
    tray_.uID = 1;
    tray_.uFlags = NIF_ICON | NIF_MESSAGE | NIF_TIP;
    tray_.uCallbackMessage = kTrayMessage;
    tray_.hIcon = static_cast<HICON>(LoadImage(
        GetModuleHandle(nullptr), MAKEINTRESOURCE(IDI_APP_ICON), IMAGE_ICON,
        GetSystemMetrics(SM_CXSMICON), GetSystemMetrics(SM_CYSMICON), 0));
    wcsncpy_s(tray_.szTip, tooltip.c_str(), _TRUNCATE);
    tray_added_ = Shell_NotifyIcon(NIM_ADD, &tray_) != 0;
  } else {
    wcsncpy_s(tray_.szTip, tooltip.c_str(), _TRUNCATE);
    tray_.uFlags = NIF_TIP;
    Shell_NotifyIcon(NIM_MODIFY, &tray_);
  }
}

void DiveShell::RemoveTray() {
  if (tray_added_) {
    Shell_NotifyIcon(NIM_DELETE, &tray_);
    tray_added_ = false;
  }
  if (tray_.hIcon) {
    DestroyIcon(tray_.hIcon);
    tray_.hIcon = nullptr;
  }
}

void DiveShell::ShowTrayMenu() {
  HMENU menu = CreatePopupMenu();
  for (size_t i = 0; i < tray_items_.size(); ++i) {
    const TrayItem& item = tray_items_[i];
    if (item.separator) {
      AppendMenu(menu, MF_SEPARATOR, 0, nullptr);
    } else {
      AppendMenu(menu, MF_STRING | (item.enabled ? 0 : MF_GRAYED),
                 kTrayMenuBase + i, item.label.c_str());
    }
  }
  POINT cursor;
  GetCursorPos(&cursor);
  SetForegroundWindow(main_window_);
  const UINT command = static_cast<UINT>(TrackPopupMenu(
      menu, TPM_RETURNCMD | TPM_NONOTIFY | TPM_RIGHTBUTTON, cursor.x, cursor.y,
      0, main_window_, nullptr));
  PostMessage(main_window_, WM_NULL, 0, 0);
  DestroyMenu(menu);
  if (command >= kTrayMenuBase && command - kTrayMenuBase < tray_items_.size()) {
    Emit(EncodableMap{{EncodableValue("type"), EncodableValue("tray")},
                      {EncodableValue("action"), EncodableValue("menu")},
                      {EncodableValue("item"),
                       EncodableValue(tray_items_[command - kTrayMenuBase].id)}});
  }
}

std::optional<LRESULT> DiveShell::HandleMainMessage(HWND hwnd, UINT message,
                                                    WPARAM wparam, LPARAM lparam) {
  if (message == SecondInstanceMessage()) {
    Emit(EncodableMap{{EncodableValue("type"), EncodableValue("secondInstance")}});
    return 0;
  }
  if (std::optional<LRESULT> frame = HandleFrameMessage(hwnd, message, wparam, lparam)) {
    return frame;
  }
  if (taskbar_created_message_ != 0 && message == taskbar_created_message_) {
    if (tray_added_) {
      tray_added_ = false;
      tray_.uFlags = NIF_ICON | NIF_MESSAGE | NIF_TIP;
      tray_added_ = Shell_NotifyIcon(NIM_ADD, &tray_) != 0;
    }
    return std::nullopt;
  }
  switch (message) {
    case WM_CLOSE:
      if (close_to_tray_) {
        ShowWindow(hwnd, SW_HIDE);
        Emit(EncodableMap{{EncodableValue("type"), EncodableValue("mainClose")}});
        return 0;
      }
      break;
    case kTaskMessage:
      RunTasks();
      return 0;
    case kPopupIoMessage:
      DrainPopupInbox();
      return 0;
    case kQuitMessage:
      DestroyWindow(hwnd);
      return 0;
    case WM_HOTKEY:
      Emit(EncodableMap{{EncodableValue("type"), EncodableValue("hotkey")},
                        {EncodableValue("id"), EncodableValue(static_cast<int>(wparam))}});
      return 0;
    case kTrayMessage:
      switch (LOWORD(lparam)) {
        case WM_LBUTTONUP:
          Emit(EncodableMap{{EncodableValue("type"), EncodableValue("tray")},
                            {EncodableValue("action"), EncodableValue("click")}});
          break;
        case WM_LBUTTONDBLCLK:
          Emit(EncodableMap{{EncodableValue("type"), EncodableValue("tray")},
                            {EncodableValue("action"), EncodableValue("doubleClick")}});
          break;
        case WM_RBUTTONUP:
        case WM_CONTEXTMENU:
          ShowTrayMenu();
          break;
      }
      return 0;
    case WM_SHOWWINDOW:
      Emit(EncodableMap{{EncodableValue("type"), EncodableValue("mainVisibility")},
                        {EncodableValue("visible"), EncodableValue(wparam != 0)}});
      break;
    case WM_ACTIVATE:
      Emit(EncodableMap{{EncodableValue("type"), EncodableValue("mainFocus")},
                        {EncodableValue("focused"),
                         EncodableValue(LOWORD(wparam) != WA_INACTIVE)}});
      break;
    case WM_DISPLAYCHANGE:
      Emit(EncodableMap{{EncodableValue("type"), EncodableValue("displayChanged")}});
      break;
    case WM_SETTINGCHANGE:
      if (wparam == SPI_SETWORKAREA) {
        Emit(EncodableMap{{EncodableValue("type"), EncodableValue("displayChanged")}});
      }
      break;
  }
  return std::nullopt;
}
