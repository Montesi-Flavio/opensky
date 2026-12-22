import { appendFileSync } from 'node:fs'
import type { HarnessCommandOverride } from './harnessCatalog'
import {
  type AgentHostLogger,
  createProtocolServer,
  type ProtocolServer
} from './protocolServer'
import {
  acquireSocketPath,
  cleanupHostFiles,
  modeOf,
  prepareHostDirectory,
  writeMeta,
  writeToken,
  type AgentHostPaths
} from './paths'
import {
  AGENT_HOST_PROTOCOL_VERSION,
  type HarnessId
} from './protocol'
import { AgentSessionRegistry } from './sessionRegistry'

export const AGENT_HOST_VERSION = '0.1.0'

export type StartAgentHostOptions = {
  paths: AgentHostPaths
  env?: NodeJS.ProcessEnv
  harnessOverrides?: Partial<Record<HarnessId, HarnessCommandOverride>>
  maxSessions?: number
  hostPid?: number
}

export type RunningAgentHost = {
  server: ProtocolServer
  paths: AgentHostPaths
  token: string
  hostPid: number
  startedAt: number
  stop: () => void
  stopped: Promise<void>
}

function createLogger(paths: AgentHostPaths): AgentHostLogger {
  return (entry) => {
    try {
      appendFileSync(
        paths.log,
        `${JSON.stringify({ ts: new Date().toISOString(), pid: process.pid, ...entry })}\n`,
        { mode: 0o600 }
      )
    } catch {
      // logging must never take the host down
    }
  }
}

/**
 * Start the detached Agent Host. Process/session truth lives here; durable
 * tasks, policy, approvals and worktrees remain in the Go control plane.
 */
export async function startAgentHost(
  options: StartAgentHostOptions
): Promise<RunningAgentHost> {
  const { paths } = options
  const log = createLogger(paths)
  const hostPid = options.hostPid ?? process.pid
  const env = options.env ?? process.env

  prepareHostDirectory(paths)
  await acquireSocketPath(paths)
  const token = writeToken(paths.token)
  const startedAt = Date.now()

  let server: ProtocolServer | null = null
  const registry = new AgentSessionRegistry({
    events: {
      onSpawned: (event) => {
        server?.broadcast({ type: 'event', event: 'spawned', ...event })
      },
      onAgentEvent: (event) => {
        server?.broadcast({ type: 'event', event: 'agent-event', ...event })
      },
      onExit: (event) => {
        server?.broadcast({ type: 'event', event: 'exit', ...event })
      }
    },
    env,
    ...(options.harnessOverrides ? { harnessOverrides: options.harnessOverrides } : {}),
    ...(options.maxSessions !== undefined ? { maxSessions: options.maxSessions } : {})
  })

  server = createProtocolServer({
    socketPath: paths.socket,
    token,
    registry,
    hostVersion: AGENT_HOST_VERSION,
    startedAt,
    hostPid,
    log,
    env,
    ...(options.harnessOverrides
      ? { harnessOverrides: options.harnessOverrides }
      : {})
  })
  await server.listening

  writeMeta(paths.meta, {
    pid: hostPid,
    startedAt,
    protocolVersion: AGENT_HOST_PROTOCOL_VERSION,
    hostVersion: AGENT_HOST_VERSION,
    socket: paths.socket,
    tokenFile: paths.token,
    dirMode: modeOf(paths.dir),
    tokenMode: modeOf(paths.token),
    socketMode: modeOf(paths.socket)
  })

  let stopped = false
  let resolveStopped: () => void = () => {}
  const stoppedPromise = new Promise<void>((resolve) => {
    resolveStopped = resolve
  })
  const stop = (): void => {
    if (stopped) return
    stopped = true
    registry.closeAll()
    void server.close().then(() => {
      cleanupHostFiles(paths)
      log({ event: 'host-stopped' })
      resolveStopped()
    })
  }
  server.onShutdownRequested(stop)

  return {
    server,
    paths,
    token,
    hostPid,
    startedAt,
    stop,
    stopped: stoppedPromise
  }
}

export function createAgentHost(options: StartAgentHostOptions): void {
  startAgentHost(options)
    .then((host) => {
      void host.stopped.then(() => process.exit(0))
      process.on('SIGTERM', () => host.stop())
      process.on('SIGINT', () => host.stop())
    })
    .catch((error: unknown) => {
      const message = error instanceof Error ? `${error.stack ?? error.message}` : String(error)
      try {
        appendFileSync(
          options.paths.log,
          `${new Date().toISOString()} startup-failed ${message}\n`
        )
      } catch {
        // no log directory
      }
      process.stderr.write(`[icode-dive-agent-host] ${message}\n`)
      process.exit(1)
    })
}
