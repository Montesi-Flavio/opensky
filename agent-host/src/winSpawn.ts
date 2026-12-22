import path from 'node:path'

/**
 * npm and other Windows package managers install CLI commands as .cmd/.bat
 * shims. Node 24 refuses to spawn those directly with shell:false, so spawn
 * them through cmd.exe with explicit quoting instead.
 */
export function isCmdShim(command: string): boolean {
  const lower = command.toLowerCase()
  return lower.endsWith('.cmd') || lower.endsWith('.bat')
}

export function quoteWindowsArg(value: string): string {
  if (value.length === 0) return '""'
  if (!/[\s"]/u.test(value)) return value
  return `"${value.replaceAll('"', '""')}"`
}

export type SpawnInvocation = {
  command: string
  args: string[]
  windowsVerbatimArguments?: boolean
}

export function commandForSpawn(
  command: string,
  args: string[],
  env: NodeJS.ProcessEnv,
  platform: NodeJS.Platform = process.platform
): SpawnInvocation {
  if (platform === 'win32' && isCmdShim(command)) {
    const comspec =
      env.ComSpec ??
      env.COMSPEC ??
      (env.SystemRoot ? path.win32.join(env.SystemRoot, 'System32', 'cmd.exe') : 'cmd.exe')
    const script = [quoteWindowsArg(command), ...args.map(quoteWindowsArg)].join(' ')
    return {
      command: comspec,
      args: ['/d', '/s', '/c', `"${script}"`],
      windowsVerbatimArguments: true
    }
  }
  return { command, args }
}
