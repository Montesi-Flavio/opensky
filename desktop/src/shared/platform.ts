export function sidecarExecutableName(platform: string): string {
  return platform === 'win32' ? 'icode-dive-sidecar.exe' : 'icode-dive-sidecar';
}

export function platformKey(platform: string, arch: string): string {
  return `${platform}-${arch}`;
}
