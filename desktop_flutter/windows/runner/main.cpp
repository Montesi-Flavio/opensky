#include <flutter/dart_project.h>
#include <flutter/flutter_view_controller.h>
#include <windows.h>

#include <functional>
#include <string>

#include "dive_shell.h"
#include "flutter_window.h"
#include "popup_process.h"
#include "utils.h"

int APIENTRY wWinMain(_In_ HINSTANCE instance, _In_opt_ HINSTANCE prev,
                      _In_ wchar_t *command_line, _In_ int show_command) {
  std::vector<std::string> command_line_arguments = GetCommandLineArguments();
  // The main process starts this executable again for each popup window.
  if (IsPopupProcess(command_line_arguments)) {
    return RunPopupProcess(command_line_arguments);
  }

  // One instance at a time: a second launch asks the running one to show
  // the Dive Bar, as Electron's requestSingleInstanceLock does.
  // Like Electron's lock, it is per profile: a run with --user-data-dir (the
  // smoke test) does not collide with the installed app.
  std::wstring mutex_name = L"Local\\iCodeDiveFlutterSingleInstance";
  for (const std::string& argument : command_line_arguments) {
    if (argument.rfind("--user-data-dir=", 0) == 0) {
      mutex_name += L"-" + std::to_wstring(std::hash<std::string>{}(argument));
    }
  }
  HANDLE instance_mutex = ::CreateMutex(nullptr, TRUE, mutex_name.c_str());
  if (::GetLastError() == ERROR_ALREADY_EXISTS) {
    HWND existing = ::FindWindow(L"FLUTTER_RUNNER_WIN32_WINDOW", L"iCode Dive");
    if (existing) {
      ::PostMessage(existing, DiveShell::SecondInstanceMessage(), 0, 0);
    }
    return EXIT_SUCCESS;
  }

  // Attach to console when present (e.g., 'flutter run') or create a
  // new console when running with a debugger.
  if (!::AttachConsole(ATTACH_PARENT_PROCESS) && ::IsDebuggerPresent()) {
    CreateAndAttachConsole();
  }

  // Initialize COM, so that it is available for use in the library and/or
  // plugins.
  ::CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);

  flutter::DartProject project(L"data");

  project.set_dart_entrypoint_arguments(std::move(command_line_arguments));

  FlutterWindow window(project);
  Win32Window::Point origin(10, 10);
  Win32Window::Size size(1080, 800);
  if (!window.Create(L"iCode Dive", origin, size)) {
    return EXIT_FAILURE;
  }
  window.SetQuitOnClose(true);

  ::MSG msg;
  while (::GetMessage(&msg, nullptr, 0, 0)) {
    ::TranslateMessage(&msg);
    ::DispatchMessage(&msg);
  }

  ::CoUninitialize();
  if (instance_mutex) {
    ::ReleaseMutex(instance_mutex);
    ::CloseHandle(instance_mutex);
  }
  return DiveShell::ExitCode();
}
