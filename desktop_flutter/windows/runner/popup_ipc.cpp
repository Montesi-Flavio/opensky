#include "popup_ipc.h"

#include <memory>

namespace popup_ipc {

namespace {

std::string Escape(const std::string& text) {
  std::string out;
  out.reserve(text.size());
  for (char c : text) {
    switch (c) {
      case '\\':
        out += "\\\\";
        break;
      case '\n':
        out += "\\n";
        break;
      case '\r':
        out += "\\r";
        break;
      default:
        out += c;
    }
  }
  return out;
}

std::string Unescape(const std::string& text) {
  std::string out;
  out.reserve(text.size());
  for (size_t i = 0; i < text.size(); ++i) {
    char c = text[i];
    if (c == '\\' && i + 1 < text.size()) {
      char next = text[++i];
      out += next == 'n' ? '\n' : next == 'r' ? '\r' : next;
    } else {
      out += c;
    }
  }
  return out;
}

}  // namespace

bool WriteFrame(HANDLE pipe, const std::string& command, const std::string& payload) {
  if (!pipe || pipe == INVALID_HANDLE_VALUE) {
    return false;
  }
  std::string frame = command;
  if (!payload.empty()) {
    frame += ' ';
    frame += Escape(payload);
  }
  frame += '\n';
  const char* data = frame.data();
  size_t left = frame.size();
  while (left > 0) {
    DWORD written = 0;
    if (!WriteFile(pipe, data, static_cast<DWORD>(left), &written, nullptr)) {
      return false;
    }
    data += written;
    left -= written;
  }
  return true;
}

void Decode(const std::string& line, std::string* command, std::string* payload) {
  const size_t space = line.find(' ');
  if (space == std::string::npos) {
    *command = line;
    payload->clear();
    return;
  }
  *command = line.substr(0, space);
  *payload = Unescape(line.substr(space + 1));
}

LineReader::LineReader(HANDLE pipe, std::function<void(std::string)> on_line,
                       std::function<void()> on_end)
    : stop_(std::make_shared<std::atomic<bool>>(false)) {
  auto stop = stop_;
  thread_ = std::thread([pipe, on_line = std::move(on_line),
                         on_end = std::move(on_end), stop]() {
    std::string buffer;
    char chunk[16384];
    while (!stop->load()) {
      DWORD read = 0;
      if (!ReadFile(pipe, chunk, sizeof(chunk), &read, nullptr) || read == 0) {
        break;
      }
      buffer.append(chunk, read);
      size_t start = 0;
      for (size_t end; (end = buffer.find('\n', start)) != std::string::npos;
           start = end + 1) {
        std::string line = buffer.substr(start, end - start);
        if (!line.empty() && line.back() == '\r') {
          line.pop_back();
        }
        if (!line.empty()) {
          on_line(std::move(line));
        }
      }
      buffer.erase(0, start);
    }
    CloseHandle(pipe);
    on_end();
  });
}

LineReader::~LineReader() {
  Stop();
}

void LineReader::Stop() {
  if (!thread_.joinable()) {
    return;
  }
  stop_->store(true);
  HANDLE handle = thread_.native_handle();
  // A read already in progress only ends when cancelled.
  do {
    CancelSynchronousIo(handle);
  } while (WaitForSingleObject(handle, 50) == WAIT_TIMEOUT);
  thread_.join();
}

void LineReader::Detach() {
  if (thread_.joinable()) {
    thread_.detach();
  }
}

}  // namespace popup_ipc
