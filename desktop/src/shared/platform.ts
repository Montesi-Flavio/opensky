export function sidecarExecutableName(platform: string): string {
  return platform === 'win32' ? 'icode-dive-sidecar.exe' : 'icode-dive-sidecar';
}

export function whisperExecutableName(platform: string): string {
  return platform === 'win32' ? 'whisper-server.exe' : 'whisper-server';
}

export function platformKey(platform: string, arch: string): string {
  return `${platform}-${arch}`;
}

export function pttShortcutLabel(platform: string): string {
  switch (platform) {
    case 'win32':
      return 'Ctrl+Shift+Space';
    default:
      return '';
  }
}
