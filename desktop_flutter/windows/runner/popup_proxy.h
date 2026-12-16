#ifndef RUNNER_POPUP_PROXY_H_
#define RUNNER_POPUP_PROXY_H_

#include <flutter/encodable_value.h>
#include <windows.h>

#include <deque>
#include <functional>
#include <memory>
#include <mutex>
#include <optional>
#include <string>
#include <vector>

#include "popup_ipc.h"

// Lines popup processes send, collected for the main thread.
struct PopupInbox {
  struct Entry {
    std::string id;
    int serial = 0;
    std::string line;  // empty: the popup process ended
  };
  std::mutex mutex;
  std::deque<Entry> entries;
};

// The main process's handle on one popup: it starts this executable again in
// popup mode (see popup_process.h) and forwards commands over a pipe. Window
// state is read straight from the popup's HWND.
class PopupProxy {
 public:
  struct Options {
    std::string id;
    std::string entrypoint;
    RECT bounds{};  // physical pixels
    bool focusable = true;
    bool click_through = false;
  };

  explicit PopupProxy(Options options);
  ~PopupProxy();

  PopupProxy(const PopupProxy&) = delete;
  PopupProxy& operator=(const PopupProxy&) = delete;

  // Starts the popup process. Its lines go to |inbox|, followed by a
  // PostMessage(|notify|, |notify_message|).
  bool Start(bool content_protection, HANDLE job, std::shared_ptr<PopupInbox> inbox,
             HWND notify, UINT notify_message);

  void SetBounds(const RECT& bounds);
  void Show(bool activate);
  void Hide();
  void SetClickThrough(bool enabled);
  void SetHitRegions(const std::optional<std::vector<RECT>>& regions);
  void Send(const std::string& message);
  void SetContentProtection(bool enabled);
  flutter::EncodableMap Info() const;

  void set_hwnd(HWND hwnd) { hwnd_ = hwnd; }
  int serial() const { return serial_; }
  const std::string& id() const { return options_.id; }

 private:
  void Write(const std::string& command, const std::string& payload = std::string());

  Options options_;
  int serial_;
  RECT bounds_;
  HWND hwnd_ = nullptr;
  HANDLE process_ = nullptr;
  DWORD process_id_ = 0;
  HANDLE to_popup_ = nullptr;  // write end of the popup's command pipe
  std::unique_ptr<popup_ipc::LineReader> reader_;
};

#endif  // RUNNER_POPUP_PROXY_H_
