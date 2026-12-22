import {
  chmodSync,
  existsSync,
  lstatSync,
  mkdirSync,
  readFileSync,
  renameSync,
  rmSync,
  statSync,
  writeFileSync
} from 'node:fs'
import { connect } from 'node:net'
import { dirname, join, resolve } from 'node:path'
import { createHash, randomBytes } from 'node:crypto'
import { tmpdir } from 'node:os'

export type AgentHostPaths = {
  dir: string
  socket: string
  token: string
  meta: string
  log: string
}

export type AgentHostMeta = {
  pid: number
  startedAt: number
  protocolVersion: number
  hostVersion: string
  socket: string
  tokenFile: string
  dirMode: string
  tokenMode: string
  socketMode?: string
}

export type HostStartupErrorCode =
  | 'PERMISSIONS'
  | 'SOCKET_IN_USE'
  | 'SOCKET_PATH_INVALID'
  | 'SOCKET_STALE_UNSAFE'

export class HostStartupError extends Error {
  constructor(
    readonly code: HostStartupErrorCode,
    message: string
  ) {
    super(message)
    this.name = 'HostStartupError'
  }
}

export const AGENT_HOST_SOCKET_NAME = 'agent-host.sock'
export const AGENT_HOST_DIR_ENV = 'ICODE_DIVE_AGENT_HOST_DIR'
export const AGENT_HOST_SOCKET_ENV = 'ICODE_DIVE_AGENT_HOST_SOCKET'
export const WINDOWS_PIPE_PREFIX = '\\\\.\\pipe\\'

/** Linux sockaddr_un.sun_path is 108 bytes including the terminator. */
const MAX_SOCKET_PATH_BYTES = 100

export function isNamedPipe(endpoint: string): boolean {
  const normalised = endpoint.replace(/\//g, '\\')
  return (
    normalised.startsWith('\\\\.\\pipe\\') || normalised.startsWith('\\\\?\\pipe\\')
  )
}

function namedPipe(namespace: string, scope: string): string {
  return `${WINDOWS_PIPE_PREFIX}${namespace}-${scope}`
}

/**
 * Stable, filesystem-safe identity for one Dive profile directory.
 * Mirrors the Workbench host's profile scoping so separate app profiles never
 * collide on a shared XDG runtime directory or Windows pipe namespace.
 */
export function profileSocketScope(profileDir: string): string {
  return createHash('sha256').update(resolve(profileDir)).digest('hex').slice(0, 12)
}

export function agentHostSocketPath(options: {
  profileDir: string
  env: NodeJS.ProcessEnv
  platform?: NodeJS.Platform
}): string {
  const { profileDir, env } = options
  const platform = options.platform ?? process.platform
  const explicit = env[AGENT_HOST_SOCKET_ENV]
  if (explicit && explicit.length > 0) return explicit
  if (platform === 'win32') {
    return namedPipe('icode-dive-agent-host', profileSocketScope(profileDir))
  }
  const xdg = env.XDG_RUNTIME_DIR
  if (xdg && xdg.length > 0) {
    const scoped = join(xdg, 'icode-dive', profileSocketScope(profileDir), AGENT_HOST_SOCKET_NAME)
    if (Buffer.byteLength(scoped) <= MAX_SOCKET_PATH_BYTES) return scoped
  }
  const fallback = join(profileDir, AGENT_HOST_SOCKET_NAME)
  if (Buffer.byteLength(fallback) <= MAX_SOCKET_PATH_BYTES) return fallback
  const scope = profileSocketScope(profileDir)
  const scopedTemp = join(tmpdir(), 'icode-dive', scope, AGENT_HOST_SOCKET_NAME)
  if (Buffer.byteLength(scopedTemp) <= MAX_SOCKET_PATH_BYTES) return scopedTemp
  return join(tmpdir(), `icode-dive-${scope}.sock`)
}

export function agentHostPathsFromEnv(env: NodeJS.ProcessEnv): AgentHostPaths {
  const dir = env[AGENT_HOST_DIR_ENV]
  if (!dir) throw new Error(`${AGENT_HOST_DIR_ENV} is required`)
  return {
    dir,
    socket: agentHostSocketPath({ profileDir: dir, env }),
    token: join(dir, 'token'),
    meta: join(dir, 'meta.json'),
    log: join(dir, 'host.log')
  }
}

export function modeOf(path: string): string {
  try {
    return (statSync(path).mode & 0o777).toString(8).padStart(3, '0')
  } catch {
    return 'unknown'
  }
}

export function prepareHostDirectory(
  paths: AgentHostPaths,
  options: { chmod?: (path: string, mode: number) => void } = {}
): void {
  const chmod = options.chmod ?? chmodSync
  mkdirSync(paths.dir, { recursive: true, mode: 0o700 })
  const pipe = isNamedPipe(paths.socket)
  const socketParent = dirname(paths.socket)
  if (!pipe) mkdirSync(socketParent, { recursive: true, mode: 0o700 })
  const sharedTempParent = !pipe && resolve(socketParent) === resolve(tmpdir())
  try {
    chmod(paths.dir, 0o700)
    if (!pipe && !sharedTempParent) chmod(socketParent, 0o700)
  } catch {
    // chmod support varies; verification below decides whether it is safe.
  }
  const supportsPosixModes = process.platform !== 'win32'
  const dirMode = modeOf(paths.dir)
  if (supportsPosixModes && (Number.parseInt(dirMode, 8) & 0o077) !== 0) {
    throw new HostStartupError(
      'PERMISSIONS',
      `Host directory ${paths.dir} has mode ${dirMode}; expected 700. Move ${AGENT_HOST_DIR_ENV} to a filesystem that enforces POSIX permissions.`
    )
  }
}

export function writeToken(path: string): string {
  const token = randomBytes(32).toString('hex')
  const temp = `${path}.tmp-${String(process.pid)}`
  writeFileSync(temp, token, { mode: 0o600 })
  try {
    chmodSync(temp, 0o600)
  } catch {
    // verified below
  }
  const mode = modeOf(temp)
  if (process.platform !== 'win32' && (Number.parseInt(mode, 8) & 0o077) !== 0) {
    rmSync(temp, { force: true })
    throw new HostStartupError(
      'PERMISSIONS',
      `Token file mode is ${mode}; expected 600. Refusing to expose the host token.`
    )
  }
  renameSync(temp, path)
  return token
}

export function readToken(path: string): string | null {
  try {
    return readFileSync(path, 'utf8').trim() || null
  } catch {
    return null
  }
}

export function writeMeta(path: string, meta: AgentHostMeta): void {
  const temp = `${path}.tmp-${String(process.pid)}`
  writeFileSync(temp, JSON.stringify(meta, null, 2), { mode: 0o600 })
  try {
    chmodSync(temp, 0o600)
  } catch {
    // metadata is non-secret
  }
  renameSync(temp, path)
}

export function readMeta(path: string): AgentHostMeta | null {
  try {
    const parsed: unknown = JSON.parse(readFileSync(path, 'utf8'))
    if (typeof parsed !== 'object' || parsed === null) return null
    const record = parsed as Record<string, unknown>
    if (typeof record.pid !== 'number') return null
    return record as unknown as AgentHostMeta
  } catch {
    return null
  }
}

function isAlive(pid: number): boolean {
  try {
    process.kill(pid, 0)
    return true
  } catch {
    return false
  }
}

export function canConnect(
  socketPath: string
): Promise<'connected' | 'refused' | 'absent' | 'unknown'> {
  return new Promise((resolve) => {
    const socket = connect(socketPath)
    const timer = setTimeout(() => {
      socket.destroy()
      resolve('unknown')
    }, 500)
    socket.once('connect', () => {
      clearTimeout(timer)
      socket.destroy()
      resolve('connected')
    })
    socket.once('error', (error: NodeJS.ErrnoException) => {
      clearTimeout(timer)
      if (error.code === 'ECONNREFUSED') resolve('refused')
      else if (error.code === 'ENOENT') resolve('absent')
      else resolve('unknown')
    })
  })
}

/**
 * Never unlink an arbitrary path. Only a socket whose recorded owner is dead
 * and which actively refuses connections is removed.
 */
export async function acquireSocketPath(paths: AgentHostPaths): Promise<void> {
  if (isNamedPipe(paths.socket)) return
  if (!existsSync(paths.socket)) return
  let stats
  try {
    stats = lstatSync(paths.socket)
  } catch {
    return
  }
  if (!stats.isSocket()) {
    throw new HostStartupError(
      'SOCKET_PATH_INVALID',
      `Refusing to use ${paths.socket}: it exists and is not a Unix socket.`
    )
  }
  const connection = await canConnect(paths.socket)
  if (connection === 'connected') {
    throw new HostStartupError(
      'SOCKET_IN_USE',
      `Another agent host is already listening on ${paths.socket}.`
    )
  }
  if (connection === 'unknown') {
    throw new HostStartupError(
      'SOCKET_STALE_UNSAFE',
      `Cannot prove ${paths.socket} is stale (connection attempt was inconclusive). Refusing to remove it.`
    )
  }
  const meta = readMeta(paths.meta)
  if (meta && isAlive(meta.pid)) {
    throw new HostStartupError(
      'SOCKET_STALE_UNSAFE',
      `Socket ${paths.socket} is not accepting connections but host pid ${String(meta.pid)} is still alive.`
    )
  }
  rmSync(paths.socket, { force: true })
}

export function cleanupHostFiles(paths: AgentHostPaths): void {
  const files = isNamedPipe(paths.socket)
    ? [paths.token, paths.meta]
    : [paths.socket, paths.token, paths.meta]
  for (const file of files) {
    try {
      rmSync(file, { force: true })
    } catch {
      // best-effort cleanup; never resurrect state
    }
  }
}
