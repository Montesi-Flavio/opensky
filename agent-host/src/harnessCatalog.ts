import { spawn } from 'node:child_process'
import { accessSync, constants, statSync } from 'node:fs'
import path from 'node:path'
import { HostOperationError } from './errors'
import { commandForSpawn } from './winSpawn'
import { claudeAdapter } from './adapters/claude'
import { codexAdapter } from './adapters/codex'
import { cursorAdapter } from './adapters/cursor'
import { geminiAdapter } from './adapters/gemini'
import { opencodeAdapter } from './adapters/opencode'
import { qwenAdapter } from './adapters/qwen'
import {
  summaryOf,
  type HarnessAdapter,
  type HarnessCommandOverride,
  type HarnessContext,
  type HarnessParser,
  type HarnessParserResult
} from './adapters/types'
import {
  type HarnessDetection,
  type HarnessId,
  type HarnessSummary,
  type PermissionMode
} from './protocol'

export type {
  HarnessCommandOverride,
  HarnessContext,
  HarnessParser,
  HarnessParserResult
}

const ADAPTERS: HarnessAdapter[] = [
  claudeAdapter,
  codexAdapter,
  opencodeAdapter,
  geminiAdapter,
  qwenAdapter,
  cursorAdapter
]
const ADAPTERS_BY_ID = new Map(ADAPTERS.map((adapter) => [adapter.id, adapter]))

export function listHarnessIds(): HarnessId[] {
  return ADAPTERS.map((adapter) => adapter.id)
}

export function listHarnessSummaries(): HarnessSummary[] {
  return ADAPTERS.map(summaryOf)
}

export function getHarnessAdapter(id: HarnessId): HarnessAdapter {
  const adapter = ADAPTERS_BY_ID.get(id)
  if (!adapter) {
    throw new HostOperationError('HARNESS_NOT_FOUND', `Unknown harness: ${String(id)}`)
  }
  return adapter
}

export function buildHarnessArgs(
  id: HarnessId,
  mode: PermissionMode,
  resumeSessionId: string | null = null,
  prompt?: string
): string[] {
  return getHarnessAdapter(id).buildArgs({
    mode,
    resumeSessionId,
    ...(prompt !== undefined ? { prompt } : {})
  })
}

export function createHarnessParser(id: HarnessId): HarnessParser {
  return getHarnessAdapter(id).createParser()
}

export type ResolvedHarnessCommand = {
  harness: HarnessId
  label: string
  command: string
  args: string[]
  promptInput: 'stdin' | 'argv'
}

export function resolveHarnessCommand(
  id: HarnessId,
  mode: PermissionMode,
  resumeSessionId: string | null,
  context: HarnessContext,
  prompt?: string
): ResolvedHarnessCommand {
  const adapter = getHarnessAdapter(id)
  const args = adapter.buildArgs({
    mode,
    resumeSessionId,
    ...(prompt !== undefined ? { prompt } : {})
  })
  const promptInput = adapter.capabilities.promptInput
  const override = context.overrides?.[id]
  if (override) {
    return {
      harness: id,
      label: adapter.label,
      command: override.command,
      args: [...(override.prefixArgs ?? []), ...args],
      promptInput
    }
  }
  const names = [adapter.command, ...adapter.aliases]
  for (const name of names) {
    const resolved = findExecutable(name, context.env)
    if (resolved) {
      return { harness: id, label: adapter.label, command: resolved, args, promptInput }
    }
  }
  throw new HostOperationError(
    'HARNESS_UNAVAILABLE',
    `${adapter.label} executable "${adapter.command}" was not found on PATH`
  )
}

function lookupEnv(
  env: NodeJS.ProcessEnv,
  key: string,
  caseInsensitive: boolean
): string | undefined {
  if (!caseInsensitive || env[key] !== undefined) return env[key]
  const lower = key.toLowerCase()
  for (const [entryKey, value] of Object.entries(env)) {
    if (entryKey.toLowerCase() === lower) return value
  }
  return undefined
}

function hasFileExtension(name: string): boolean {
  const dot = name.lastIndexOf('.')
  if (dot <= 0 || dot === name.length - 1) return false
  return /^[A-Za-z0-9]+$/u.test(name.slice(dot + 1))
}

function windowsPathExtensions(env: NodeJS.ProcessEnv): string[] {
  const value = lookupEnv(env, 'PATHEXT', true) ?? '.COM;.EXE;.BAT;.CMD'
  const seen = new Set<string>()
  const exts: string[] = []
  for (const raw of value.split(';')) {
    const ext = raw.trim()
    if (ext.length === 0 || ext.toUpperCase() === '.PS1') continue
    const key = ext.toUpperCase()
    if (seen.has(key)) continue
    seen.add(key)
    exts.push(ext)
  }
  return exts.length > 0 ? exts : ['.EXE', '.CMD']
}

function isExecutableFile(candidate: string, platform: NodeJS.Platform): boolean {
  try {
    const stat = statSync(candidate)
    if (!stat.isFile() || stat.size === 0) return false
    if (platform !== 'win32') {
      accessSync(candidate, constants.X_OK)
    }
    return true
  } catch {
    return false
  }
}

export function findExecutable(
  name: string,
  env: NodeJS.ProcessEnv,
  platform: NodeJS.Platform = process.platform
): string | null {
  if (name.length === 0 || name.includes('\u0000')) return null
  const hasPathSeparator = name.includes('/') || name.includes('\\')
  if (hasPathSeparator || path.isAbsolute(name)) {
    const resolved = path.resolve(name)
    return isExecutableFile(resolved, platform) ? resolved : null
  }
  const pathValue = lookupEnv(env, 'PATH', platform === 'win32')
  if (!pathValue) return null
  const separator = platform === 'win32' ? ';' : ':'
  const extensions =
    platform === 'win32' && !hasFileExtension(name) ? windowsPathExtensions(env) : ['']
  for (const entry of pathValue.split(separator)) {
    if (entry.length === 0) continue
    for (const extension of extensions) {
      const candidate = path.join(entry, `${name}${extension}`)
      if (isExecutableFile(candidate, platform)) return candidate
    }
  }
  return null
}

type ProbeResult = {
  stdout: string
  stderr: string
  exitCode: number | null
  signal: NodeJS.Signals | null
  timedOut: boolean
  error?: NodeJS.ErrnoException
}

const PROBE_CAPTURE_BYTES = 8 * 1024
const PROBE_TIMEOUT_MS = 5_000

function trimPartialUtf8(buffer: Buffer): string {
  return buffer.toString('utf8').replace(/\uFFFD+$/u, '')
}

function runVersionProbe(
  command: string,
  args: string[],
  env: NodeJS.ProcessEnv
): Promise<ProbeResult> {
  return new Promise((resolve) => {
    const stdout: Buffer[] = []
    const stderr: Buffer[] = []
    let stdoutBytes = 0
    let stderrBytes = 0
    let settled = false
    let timedOut = false
    const finish = (result: ProbeResult): void => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      resolve(result)
    }
    const capture = (target: Buffer[], current: number, chunk: Buffer): number => {
      const remaining = PROBE_CAPTURE_BYTES - current
      if (remaining > 0) target.push(chunk.subarray(0, remaining))
      return Math.min(PROBE_CAPTURE_BYTES, current + chunk.length)
    }
    let child: ReturnType<typeof spawn>
    try {
      const invocation = commandForSpawn(command, args, env)
      child = spawn(invocation.command, invocation.args, {
        env: { ...env, NO_COLOR: '1', CI: '1' },
        stdio: ['ignore', 'pipe', 'pipe'],
        windowsHide: true,
        shell: false,
        ...(invocation.windowsVerbatimArguments ? { windowsVerbatimArguments: true } : {})
      })
    } catch (error) {
      resolve({
        stdout: '',
        stderr: '',
        exitCode: null,
        signal: null,
        timedOut: false,
        error: error as NodeJS.ErrnoException
      })
      return
    }
    const timer = setTimeout(() => {
      timedOut = true
      try {
        child.kill('SIGKILL')
      } catch {
        // already gone
      }
    }, PROBE_TIMEOUT_MS)
    child.stdout?.on('data', (chunk: Buffer) => {
      stdoutBytes = capture(stdout, stdoutBytes, chunk)
    })
    child.stderr?.on('data', (chunk: Buffer) => {
      stderrBytes = capture(stderr, stderrBytes, chunk)
    })
    child.once('error', (error: NodeJS.ErrnoException) => {
      finish({
        stdout: trimPartialUtf8(Buffer.concat(stdout)),
        stderr: trimPartialUtf8(Buffer.concat(stderr)),
        exitCode: null,
        signal: null,
        timedOut,
        error
      })
    })
    child.once('close', (code, signal) => {
      finish({
        stdout: trimPartialUtf8(Buffer.concat(stdout)),
        stderr: trimPartialUtf8(Buffer.concat(stderr)),
        exitCode: code,
        signal,
        timedOut
      })
    })
  })
}

function parseVersion(text: string): string | undefined {
  const match = text.match(/\b\d+\.\d+(?:\.\d+)?(?:[-+][0-9A-Za-z.-]+)?\b/u)
  return match?.[0]
}

function summarizeProbeDetail(result: ProbeResult): string | undefined {
  const text = `${result.stdout}\n${result.stderr}`.trim()
  if (text.length === 0) return undefined
  const firstLine = text.split(/\r?\n/u).find((line) => line.trim().length > 0) ?? text
  return firstLine.trim().slice(0, 1_000)
}

export async function detectHarness(
  id: HarnessId,
  context: HarnessContext
): Promise<HarnessDetection> {
  const adapter = getHarnessAdapter(id)
  const override = context.overrides?.[id]
  let command: string | null
  let probeArgs: string[]
  if (override) {
    command = override.command
    probeArgs = [...(override.prefixArgs ?? []), ...adapter.versionArgs]
  } else {
    command = null
    for (const name of [adapter.command, ...adapter.aliases]) {
      command = findExecutable(name, context.env)
      if (command) break
    }
    probeArgs = adapter.versionArgs
  }
  if (!command) {
    return {
      harness: id,
      status: 'unavailable',
      reason: 'not_found',
      detail: `${adapter.command} was not found on PATH`
    }
  }
  const probe = await runVersionProbe(command, probeArgs, context.env)
  if (probe.timedOut) {
    return {
      harness: id,
      status: 'detection_failed',
      command,
      reason: 'timeout',
      detail: `${adapter.label} version probe timed out`
    }
  }
  if (probe.error) {
    if (probe.error.code === 'ENOENT') {
      return {
        harness: id,
        status: 'unavailable',
        reason: 'not_found',
        detail: `${adapter.label} executable was not found`
      }
    }
    return {
      harness: id,
      status: 'detection_failed',
      command,
      reason: 'spawn_error',
      detail: probe.error.message
    }
  }
  if (probe.exitCode === null) {
    return {
      harness: id,
      status: 'unavailable',
      command,
      reason: 'terminated_by_signal',
      detail: `signal ${String(probe.signal ?? 'unknown')}`
    }
  }
  if (probe.exitCode !== 0) {
    return {
      harness: id,
      status: 'unavailable',
      command,
      reason: 'nonzero_exit',
      detail: summarizeProbeDetail(probe) ?? `exit code ${String(probe.exitCode)}`
    }
  }
  const version = parseVersion(`${probe.stdout}\n${probe.stderr}`)
  return {
    harness: id,
    status: 'available',
    command,
    ...(version ? { version } : {}),
    ...(summarizeProbeDetail(probe) && !version
      ? { detail: summarizeProbeDetail(probe) }
      : {})
  }
}
