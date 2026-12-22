import { spawn, type ChildProcess, type SpawnOptions } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { statSync } from 'node:fs'
import { constants as osConstants } from 'node:os'
import path from 'node:path'
import { HostOperationError, messageOf } from './errors'
import {
  createHarnessParser,
  resolveHarnessCommand,
  type HarnessCommandOverride,
  type HarnessParser
} from './harnessCatalog'
import {
  MAX_FRAME_BYTES,
  type AgentEventPayload,
  type AgentEventRecord,
  type AgentSessionStatus,
  type CreateOrAttachParams,
  type CreateOrAttachPayload,
  type HarnessId,
  type SessionInfo,
  type SessionSnapshot,
  type SessionSnapshotPayload
} from './protocol'

export const MAX_SESSIONS = 64
const MAX_SNAPSHOT_EVENTS = 2_000
const MAX_SNAPSHOT_BYTES = 2 * 1024 * 1024
const MAX_STDERR_BYTES = 64 * 1024
const MAX_STDOUT_BUFFER_CHARS = MAX_FRAME_BYTES
const KILL_GRACE_MS = 1_500

const HOST_OWNED_ENV = [
  'ELECTRON_RUN_AS_NODE',
  'ICODE_DIVE_AGENT_HOST_DIR',
  'ICODE_DIVE_AGENT_HOST_SOCKET',
  'ICODE_DIVE_AGENT_HOST_SESSION_ID',
  'ICODE_DIVE_AGENT_HOST_SESSION_INCARNATION'
] as const

export type SessionRegistryEvents = {
  onSpawned: (event: {
    sessionId: string
    incarnationId: string
    pid: number
  }) => void
  onAgentEvent: (event: {
    sessionId: string
    incarnationId: string
    seq: number
    payload: AgentEventPayload
  }) => void
  onExit: (event: {
    sessionId: string
    incarnationId: string
    exitCode: number | null
    signal: number | null
    requested: boolean
    status: Extract<AgentSessionStatus, 'completed' | 'failed' | 'cancelled'>
  }) => void
}

export type SessionRegistryOptions = {
  events: SessionRegistryEvents
  env?: NodeJS.ProcessEnv
  harnessOverrides?: Partial<Record<HarnessId, HarnessCommandOverride>>
  now?: () => number
  maxSessions?: number
}

type SessionEntry = {
  info: SessionInfo
  parser: HarnessParser
  child: ChildProcess | null
  stdoutBuffer: string
  stderr: string
  events: AgentEventRecord[]
  eventBytes: number
  nextSeq: number
  truncated: boolean
  finalized: boolean
  killTimer: NodeJS.Timeout | null
}

type SpawnTarget = {
  command: string
  args: string[]
  options: SpawnOptions
}

function isCmdShim(command: string): boolean {
  const lower = command.toLowerCase()
  return lower.endsWith('.cmd') || lower.endsWith('.bat')
}

function quoteWindowsArg(value: string): string {
  if (value.length === 0) return '""'
  if (!/[\s"]/u.test(value)) return value
  return `"${value.replaceAll('"', '""')}"`
}

function spawnTarget(
  command: string,
  args: string[],
  env: NodeJS.ProcessEnv,
  cwd: string
): SpawnTarget {
  const base: SpawnOptions = {
    cwd,
    env,
    stdio: ['pipe', 'pipe', 'pipe'],
    windowsHide: true,
    shell: false
  }
  if (process.platform === 'win32' && isCmdShim(command)) {
    const comspec =
      env.ComSpec ??
      env.COMSPEC ??
      (env.SystemRoot ? path.join(env.SystemRoot, 'System32', 'cmd.exe') : 'cmd.exe')
    const script = [quoteWindowsArg(command), ...args.map(quoteWindowsArg)].join(' ')
    return {
      command: comspec,
      args: ['/d', '/s', '/c', `"${script}"`],
      options: { ...base, windowsVerbatimArguments: true }
    }
  }
  return {
    command,
    args,
    options: {
      ...base,
      detached: process.platform !== 'win32'
    }
  }
}

function buildSessionEnv(
  base: NodeJS.ProcessEnv,
  extra: Record<string, string> | undefined,
  sessionId: string,
  incarnationId: string
): NodeJS.ProcessEnv {
  const env: NodeJS.ProcessEnv = {}
  for (const [key, value] of Object.entries(base)) {
    if (value === undefined) continue
    if (key === 'ELECTRON_RUN_AS_NODE') continue
    env[key] = value
  }
  for (const [key, value] of Object.entries(extra ?? {})) {
    if ((HOST_OWNED_ENV as readonly string[]).includes(key)) continue
    env[key] = value
  }
  for (const key of HOST_OWNED_ENV) delete env[key]
  env.ICODE_DIVE_AGENT_HOST_SESSION_ID = sessionId
  env.ICODE_DIVE_AGENT_HOST_SESSION_INCARNATION = incarnationId
  return env
}

function signalNumber(signal: NodeJS.Signals | null): number | null {
  if (!signal) return null
  const value = (osConstants.signals as Record<string, number | undefined>)[signal]
  return typeof value === 'number' ? value : null
}

function errorDetail(stderr: string, fallback: string): string {
  const text = stderr.trim()
  if (text.length === 0) return fallback
  return text.length > 4_000 ? `${text.slice(0, 4_000)}…` : text
}

function copyPayload(payload: AgentEventPayload): AgentEventPayload {
  return { ...payload }
}

function copyInfo(info: SessionInfo): SessionInfo {
  return { ...info }
}

export class AgentSessionRegistry {
  private readonly sessions = new Map<string, SessionEntry>()
  private readonly events: SessionRegistryEvents
  private readonly env: NodeJS.ProcessEnv
  private readonly harnessOverrides:
    | Partial<Record<HarnessId, HarnessCommandOverride>>
    | undefined
  private readonly now: () => number
  private readonly maxSessions: number

  constructor(options: SessionRegistryOptions) {
    this.events = options.events
    this.env = options.env ?? process.env
    this.harnessOverrides = options.harnessOverrides
    this.now = options.now ?? Date.now
    this.maxSessions = options.maxSessions ?? MAX_SESSIONS
  }

  createOrAttach(params: CreateOrAttachParams): CreateOrAttachPayload {
    const existing = this.sessions.get(params.sessionId)
    if (existing) {
      if (
        existing.info.status === 'starting' ||
        existing.info.status === 'live' ||
        params.attachOnly === true
      ) {
        if (
          existing.info.status === 'starting' ||
          existing.info.status === 'live'
        ) {
          if (params.attachOnly !== true && params.prompt !== undefined) {
            throw new HostOperationError(
              'SESSION_LIVE',
              `Agent session "${params.sessionId}" is still live; wait for it to finish before sending another prompt`,
              `incarnation ${existing.info.incarnationId} is active`
            )
          }
          return {
            ...copyInfo(existing.info),
            created: false,
            snapshot: this.snapshotOf(existing)
          }
        }
        return {
          ...copyInfo(existing.info),
          created: false,
          snapshot: this.snapshotOf(existing)
        }
      }
    } else if (params.attachOnly === true) {
      throw new HostOperationError(
        'SESSION_NOT_FOUND',
        `Agent session "${params.sessionId}" does not exist`
      )
    }

    if (!existing) this.ensureCapacity()
    const entry = this.startSession(params)
    this.sessions.set(params.sessionId, entry)
    return {
      ...copyInfo(entry.info),
      created: true,
      snapshot: this.snapshotOf(entry)
    }
  }

  kill(sessionId: string, incarnationId: string): { signaled: boolean } {
    const entry = this.requireSession(sessionId)
    if (entry.info.incarnationId !== incarnationId) {
      throw new HostOperationError(
        'STALE_INCARNATION',
        `Session "${sessionId}" is no longer running incarnation ${incarnationId}`,
        `current incarnation is ${entry.info.incarnationId}`
      )
    }
    if (
      (entry.info.status !== 'starting' && entry.info.status !== 'live') ||
      entry.child === null
    ) {
      return { signaled: false }
    }
    entry.info.stopRequested = true
    this.terminateTree(entry)
    return { signaled: true }
  }

  list(): SessionInfo[] {
    return [...this.sessions.values()]
      .map((entry) => copyInfo(entry.info))
      .sort((left, right) => left.createdAt - right.createdAt)
  }

  liveCount(): number {
    let count = 0
    for (const entry of this.sessions.values()) {
      if (entry.info.status === 'starting' || entry.info.status === 'live') count += 1
    }
    return count
  }

  snapshot(sessionId: string): SessionSnapshotPayload {
    const entry = this.requireSession(sessionId)
    return { ...copyInfo(entry.info), snapshot: this.snapshotOf(entry) }
  }

  closeAll(): void {
    for (const entry of this.sessions.values()) {
      if (entry.killTimer !== null) {
        clearTimeout(entry.killTimer)
        entry.killTimer = null
      }
      if (entry.child && (entry.info.status === 'starting' || entry.info.status === 'live')) {
        this.terminateTree(entry, true)
      }
    }
  }

  private ensureCapacity(): void {
    if (this.sessions.size < this.maxSessions) return
    for (const [sessionId, entry] of this.sessions) {
      if (entry.info.status !== 'starting' && entry.info.status !== 'live') {
        this.sessions.delete(sessionId)
        return
      }
    }
    throw new HostOperationError(
      'SESSION_LIVE',
      `At most ${String(this.maxSessions)} agent sessions can be retained`
    )
  }

  private requireSession(sessionId: string): SessionEntry {
    const entry = this.sessions.get(sessionId)
    if (!entry) {
      throw new HostOperationError(
        'SESSION_NOT_FOUND',
        `Agent session "${sessionId}" does not exist`
      )
    }
    return entry
  }

  private snapshotOf(entry: SessionEntry): SessionSnapshot {
    return {
      nextSeq: entry.nextSeq,
      events: entry.events.map((record) => ({
        seq: record.seq,
        payload: copyPayload(record.payload)
      })),
      truncated: entry.truncated
    }
  }

  private startSession(params: CreateOrAttachParams): SessionEntry {
    if (!statSync(params.cwd, { throwIfNoEntry: false })?.isDirectory()) {
      throw new HostOperationError(
        'CWD_INVALID',
        `Working directory is not a directory: ${params.cwd}`
      )
    }
    const permissionMode = params.permissionMode ?? 'read_only'
    const cwd = path.resolve(params.cwd)
    const prompt = params.prompt ?? ''
    const resolved = resolveHarnessCommand(
      params.harness,
      permissionMode,
      params.resumeSessionId ?? null,
      { env: this.env, ...(this.harnessOverrides ? { overrides: this.harnessOverrides } : {}) },
      prompt
    )
    const createdAt = this.now()
    let incarnationId = randomBytes(8).toString('hex')
    while (incarnationId === params.sessionId) {
      incarnationId = randomBytes(8).toString('hex')
    }
    const env = buildSessionEnv(
      this.env,
      params.env,
      params.sessionId,
      incarnationId
    )
    const target = spawnTarget(resolved.command, resolved.args, env, cwd)
    const parser = createHarnessParser(params.harness)
    const entry: SessionEntry = {
      info: {
        sessionId: params.sessionId,
        incarnationId,
        harness: params.harness,
        permissionMode,
        cwd,
        pid: -1,
        status: 'starting',
        exitCode: null,
        nativeSessionId: null,
        stopRequested: false,
        createdAt,
        startedAt: null,
        finishedAt: null,
        error: null
      },
      parser,
      child: null,
      stdoutBuffer: '',
      stderr: '',
      events: [],
      eventBytes: 0,
      nextSeq: 0,
      truncated: false,
      finalized: false,
      killTimer: null
    }

    let child: ChildProcess
    try {
      child = spawn(target.command, target.args, target.options)
    } catch (error) {
      throw new HostOperationError(
        'SPAWN_FAILED',
        `Could not start ${resolved.label}: ${messageOf(error)}`
      )
    }
    entry.child = child
    const pid = child.pid ?? -1
    entry.info.pid = pid
    entry.info.startedAt = this.now()
    entry.info.status = pid > 0 ? 'live' : 'starting'
    if (pid > 0) {
      this.events.onSpawned({
        sessionId: params.sessionId,
        incarnationId,
        pid
      })
    }

    child.stdout?.on('data', (chunk: Buffer | string) => {
      this.onStdout(entry, chunk.toString())
    })
    child.stderr?.on('data', (chunk: Buffer | string) => {
      this.appendStderr(entry, chunk.toString())
    })
    child.once('error', (error) => {
      if (entry.finalized) return
      entry.info.error = `Could not run ${resolved.label}: ${messageOf(error)}`
      this.finalize(entry, null, null)
    })
    child.once('exit', (code, signal) => {
      this.finalize(entry, code, signal)
    })

    if (resolved.promptInput === 'stdin' && prompt.length > 0) {
      child.stdin?.on('error', () => {
        // The process may exit before consuming stdin; exit truth is on `exit`.
      })
      child.stdin?.end(prompt)
    } else {
      child.stdin?.end()
    }
    return entry
  }

  private onStdout(entry: SessionEntry, chunk: string): void {
    entry.stdoutBuffer += chunk
    if (entry.stdoutBuffer.length > MAX_STDOUT_BUFFER_CHARS && !entry.stdoutBuffer.includes('\n')) {
      entry.info.error = 'Agent output line exceeded the host frame limit'
      this.terminateTree(entry, true)
      return
    }
    for (;;) {
      const index = entry.stdoutBuffer.indexOf('\n')
      if (index === -1) return
      const line = entry.stdoutBuffer.slice(0, index)
      entry.stdoutBuffer = entry.stdoutBuffer.slice(index + 1)
      this.pushParserLine(entry, line)
    }
  }

  private pushParserLine(entry: SessionEntry, line: string): void {
    const payloads = entry.parser.pushLine(line)
    for (const payload of payloads) this.appendEvent(entry, payload)
  }

  private appendStderr(entry: SessionEntry, chunk: string): void {
    if (entry.stderr.length >= MAX_STDERR_BYTES) return
    const remaining = MAX_STDERR_BYTES - entry.stderr.length
    entry.stderr += chunk.slice(0, remaining)
  }

  private appendEvent(entry: SessionEntry, payload: AgentEventPayload): void {
    if (payload.kind === 'native_session' && payload.nativeSessionId) {
      entry.info.nativeSessionId = payload.nativeSessionId
    }
    const record: AgentEventRecord = { seq: entry.nextSeq, payload: copyPayload(payload) }
    entry.nextSeq += 1
    entry.events.push(record)
    entry.eventBytes += Buffer.byteLength(JSON.stringify(payload), 'utf8') + 32
    while (
      entry.events.length > MAX_SNAPSHOT_EVENTS ||
      entry.eventBytes > MAX_SNAPSHOT_BYTES
    ) {
      const removed = entry.events.shift()
      if (!removed) break
      entry.eventBytes -= Buffer.byteLength(JSON.stringify(removed.payload), 'utf8') + 32
      entry.truncated = true
    }
    this.events.onAgentEvent({
      sessionId: entry.info.sessionId,
      incarnationId: entry.info.incarnationId,
      seq: record.seq,
      payload
    })
  }

  private finalize(entry: SessionEntry, code: number | null, signal: NodeJS.Signals | null): void {
    if (entry.finalized) return
    entry.finalized = true
    if (entry.killTimer !== null) {
      clearTimeout(entry.killTimer)
      entry.killTimer = null
    }
    if (entry.stdoutBuffer.length > 0) {
      this.pushParserLine(entry, entry.stdoutBuffer)
      entry.stdoutBuffer = ''
    }
    const parsed = entry.parser.finish()
    for (const payload of parsed.events) this.appendEvent(entry, payload)
    if (parsed.nativeSessionId !== null) {
      entry.info.nativeSessionId = parsed.nativeSessionId
    }
    const requested = entry.info.stopRequested
    let status: Extract<AgentSessionStatus, 'completed' | 'failed' | 'cancelled'>
    if (requested) {
      status = 'cancelled'
    } else if (code === 0 && parsed.error === null && entry.info.error === null) {
      status = 'completed'
    } else {
      status = 'failed'
    }
    if (entry.info.error === null) {
      if (parsed.error !== null) {
        entry.info.error = parsed.error
      } else if (status === 'failed') {
        entry.info.error = errorDetail(
          entry.stderr,
          code === null
            ? `Agent terminated by signal ${String(signal ?? 'unknown')}`
            : `Agent exited with code ${String(code)}`
        )
      }
    }
    entry.info.status = status
    entry.info.exitCode = code
    entry.info.finishedAt = this.now()
    this.events.onExit({
      sessionId: entry.info.sessionId,
      incarnationId: entry.info.incarnationId,
      exitCode: code,
      signal: signalNumber(signal),
      requested,
      status
    })
  }

  private terminateTree(entry: SessionEntry, immediate = false): void {
    const child = entry.child
    if (!child || child.pid === undefined) return
    const pid = child.pid
    if (process.platform === 'win32') {
      const taskkill = path.join(
        this.env.SystemRoot ?? this.env.SYSTEMROOT ?? 'C:\\Windows',
        'System32',
        'taskkill.exe'
      )
      try {
        const killer = spawn(taskkill, ['/PID', String(pid), '/T', '/F'], {
          stdio: 'ignore',
          windowsHide: true,
          shell: false
        })
        killer.once('error', () => {
          try {
            child.kill()
          } catch {
            // already gone
          }
        })
      } catch {
        try {
          child.kill()
        } catch {
          // already gone
        }
      }
      return
    }
    try {
      process.kill(-pid, immediate ? 'SIGKILL' : 'SIGTERM')
    } catch {
      try {
        child.kill(immediate ? 'SIGKILL' : 'SIGTERM')
      } catch {
        return
      }
    }
    if (!immediate) {
      entry.killTimer = setTimeout(() => {
        entry.killTimer = null
        if (entry.finalized) return
        try {
          process.kill(-pid, 'SIGKILL')
        } catch {
          try {
            child.kill('SIGKILL')
          } catch {
            // already gone
          }
        }
      }, KILL_GRACE_MS)
      entry.killTimer.unref?.()
    }
  }
}
