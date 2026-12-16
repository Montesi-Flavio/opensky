#ifndef RUNNER_POPUP_IPC_H_
#define RUNNER_POPUP_IPC_H_

#include <windows.h>

#include <atomic>
#include <functional>
#include <memory>
#include <string>
#include <thread>

// Line protocol between the main process and a popup process, over two
// anonymous pipes. One frame per line: "<command> <payload>\n", where the
// payload escapes '\\', '\n' and '\r'.
//
// main -> popup: bounds l,t,r,b | show 0|1 | hide | click 0|1 |
//                regions none|l,t,r,b;... | protect 0|1 | send <json> | quit
// popup -> main: hwnd <value> | message <json> | focus 0|1 | moved
namespace popup_ipc {

bool WriteFrame(HANDLE pipe, const std::string& command,
                const std::string& payload = std::string());

// Splits a raw line into its command and unescaped payload.
void Decode(const std::string& line, std::string* command, std::string* payload);

// Reads lines from |pipe| on its own thread until the pipe closes or Stop()
// is called. |on_line| runs on that thread for each line; |on_end| once at
// the end. The reader owns |pipe| and closes it.
class LineReader {
 public:
  LineReader(HANDLE pipe, std::function<void(std::string)> on_line,
             std::function<void()> on_end);
  ~LineReader();

  LineReader(const LineReader&) = delete;
  LineReader& operator=(const LineReader&) = delete;

  // Cancels a pending read and waits for the thread.
  void Stop();
  // Lets the thread run to the end of the pipe on its own.
  void Detach();

 private:
  std::thread thread_;
  std::shared_ptr<std::atomic<bool>> stop_;
};

}  // namespace popup_ipc

#endif  // RUNNER_POPUP_IPC_H_
