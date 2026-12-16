#ifndef RUNNER_POPUP_PROCESS_H_
#define RUNNER_POPUP_PROCESS_H_

#include <string>
#include <vector>

// Command-line flag that starts this executable as a popup host instead of
// the main application. The main process passes it to its children.
inline constexpr char kPopupFlag[] = "--dive-popup=";

// True when |args| ask this process to host one popup window.
bool IsPopupProcess(const std::vector<std::string>& args);

// Hosts one popup window until the main process asks it to quit or goes
// away. Returns the process exit code.
int RunPopupProcess(const std::vector<std::string>& args);

#endif  // RUNNER_POPUP_PROCESS_H_
