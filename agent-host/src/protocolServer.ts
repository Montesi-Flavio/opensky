import { createServer, type Server } from 'node:net'
import { timingSafeEqual } from 'node:crypto'
import { chmodSync } from 'node:fs'
import { ClientConnection } from './clientConnection'
import { toHostError } from './errors'
import {
  detectHarness,
  listHarnessIds,
  listHarnessSummaries,
  type HarnessCommandOverride
} from './harnessCatalog'
import { isNamedPipe } from './paths'
import {
  AGENT_HOST_PROTOCOL_VERSION,
  HELLO_TIMEOUT_MS,
  checkHelloProtocolVersion,
  type DetectHarnessesPayload,
  type HarnessId,
  type HostError,
  type HostEvent,
  type HostHelloResponse,
  type HostRequest,
  type HostResponse,
  type ListHarnessesPayload,
  type ListSessionsPayload,
  type ShutdownIfIdlePayload
} from './protocol'
import type { AgentSessionRegistry } from './sessionRegistry'

export type AgentHostLogger = (entry: Record<string, unknown>) => void

export type ProtocolServerOptions = {
  socketPath: string
  token: string
  registry: AgentSessionRegistry
  hostVersion: string
  startedAt: number
  log: AgentHostLogger
  env?: NodeJS.ProcessEnv
  harnessOverrides?: Partial<Record<HarnessId, HarnessCommandOverride>>
  hostPid?: number
}

export type ProtocolServer = {
  listening: Promise<void>
  close: () => Promise<void>
  broadcast: (event: HostEvent) => void
  connectedClients: () => number
  requestShutdown: () => void
  onShutdownRequested: (listener: () => void) => void
}

function extractRequestId(raw: string): string {
  try {
    const parsed = JSON.parse(raw) as { id?: unknown }
    return typeof parsed.id === 'string' && parsed.id.length > 0 ? parsed.id : 'invalid'
  } catch {
    return 'invalid'
  }
}

function tokenMatches(expected: string, received: string): boolean {
  const a = Buffer.from(expected)
  const b = Buffer.from(received)
  if (a.length !== b.length) return false
  return timingSafeEqual(a, b)
}

export function createProtocolServer(options: ProtocolServerOptions): ProtocolServer {
  const hostPid = options.hostPid ?? process.pid
  const clients = new Set<ClientConnection>()
  const authenticatedClients = new WeakSet<ClientConnection>()
  const helloTimers = new Map<ClientConnection, NodeJS.Timeout>()
  let server: Server | null = null
  let shuttingDown = false
  let shutdownListener: (() => void) | null = null
  const env = options.env ?? process.env

  const respond = (client: ClientConnection, id: string, payload: unknown): void => {
    const response: HostResponse = { type: 'response', id, ok: true, payload }
    client.sendResponse(response)
  }

  const fail = (client: ClientConnection, id: string, error: HostError): void => {
    const response: HostResponse = { type: 'response', id, ok: false, error }
    client.sendResponse(response)
  }

  const broadcast = (event: HostEvent): void => {
    for (const client of clients) {
      if (authenticatedClients.has(client)) client.sendEvent(event)
    }
  }

  const handleRequest = async (
    client: ClientConnection,
    request: HostRequest
  ): Promise<void> => {
    try {
      switch (request.method) {
        case 'createOrAttach': {
          const result = options.registry.createOrAttach(request.params)
          client.clearLag(`${result.sessionId}:${result.incarnationId}`)
          respond(client, request.id, result)
          return
        }
        case 'kill': {
          const result = options.registry.kill(
            request.params.sessionId,
            request.params.incarnationId
          )
          respond(client, request.id, result)
          return
        }
        case 'listSessions': {
          const payload: ListSessionsPayload = {
            hostPid,
            startedAt: options.startedAt,
            sessions: options.registry.list(),
            liveSessions: options.registry.liveCount(),
            connectedClients: clients.size
          }
          respond(client, request.id, payload)
          return
        }
        case 'sessionSnapshot': {
          respond(client, request.id, options.registry.snapshot(request.params.sessionId))
          return
        }
        case 'listHarnesses': {
          const payload: ListHarnessesPayload = { harnesses: listHarnessSummaries() }
          respond(client, request.id, payload)
          return
        }
        case 'detectHarnesses': {
          const ids =
            request.params.harness !== undefined
              ? [request.params.harness]
              : listHarnessIds()
          const results = await Promise.all(
            ids.map((id) =>
              detectHarness(id, {
                env,
                ...(options.harnessOverrides
                  ? { overrides: options.harnessOverrides }
                  : {})
              })
            )
          )
          const payload: DetectHarnessesPayload = { results }
          respond(client, request.id, payload)
          return
        }
        case 'ping': {
          respond(client, request.id, { hostPid })
          return
        }
        case 'shutdownIfIdle': {
          const live = options.registry.liveCount()
          const others = Math.max(0, clients.size - 1)
          if (live > 0) {
            const payload: ShutdownIfIdlePayload = {
              shutdown: false,
              reason: 'live_sessions',
              liveSessions: live,
              connectedClients: clients.size
            }
            respond(client, request.id, payload)
            return
          }
          if (others > 0) {
            const payload: ShutdownIfIdlePayload = {
              shutdown: false,
              reason: 'connected_clients',
              liveSessions: live,
              connectedClients: clients.size
            }
            respond(client, request.id, payload)
            return
          }
          const payload: ShutdownIfIdlePayload = {
            shutdown: true,
            reason: 'idle',
            liveSessions: 0,
            connectedClients: 1
          }
          respond(client, request.id, payload)
          requestShutdown()
          return
        }
        case 'shutdown': {
          respond(client, request.id, {})
          requestShutdown()
          return
        }
        default: {
          const unknown = request as unknown as { id: string }
          fail(client, unknown.id, {
            code: 'BAD_REQUEST',
            message: 'Unsupported method'
          })
        }
      }
    } catch (error) {
      fail(client, request.id, toHostError(error))
    }
  }

  const clearHelloTimer = (client: ClientConnection): void => {
    const timer = helloTimers.get(client)
    if (timer) {
      clearTimeout(timer)
      helloTimers.delete(client)
    }
  }

  const sendHelloFailure = (client: ClientConnection, error: HostError): void => {
    clearHelloTimer(client)
    client.send({ type: 'hello', ok: false, error })
    client.destroy()
  }

  const handleFrame = (client: ClientConnection, raw: string): void => {
    const parsed = client.parseFrame(raw)
    if (!parsed.ok) {
      const { error } = parsed
      const id = extractRequestId(raw)
      fail(client, id, {
        code: error.code,
        message: error.message,
        ...(error.detail ? { detail: error.detail } : {})
      })
      if (error.fatal) client.destroy()
      return
    }
    const message = parsed.value
    if (message.type === 'hello') {
      const versionError = checkHelloProtocolVersion(message)
      if (versionError) {
        sendHelloFailure(client, versionError)
        return
      }
      if (!tokenMatches(options.token, message.token)) {
        options.log({ event: 'auth-failed', clientId: message.clientId })
        sendHelloFailure(client, { code: 'AUTH_FAILED', message: 'Invalid host token' })
        return
      }
      clearHelloTimer(client)
      authenticatedClients.add(client)
      const hello: HostHelloResponse = {
        type: 'hello',
        ok: true,
        protocolVersion: AGENT_HOST_PROTOCOL_VERSION,
        hostPid,
        startedAt: options.startedAt,
        hostVersion: options.hostVersion
      }
      client.send(hello)
      options.log({ event: 'client-connected', clientId: message.clientId })
      return
    }

    if (!authenticatedClients.has(client)) {
      fail(client, message.id, {
        code: 'AUTH_FAILED',
        message: 'Hello handshake required'
      })
      client.destroy()
      return
    }
    void handleRequest(client, message).catch((error: unknown) => {
      fail(client, message.id, toHostError(error))
    })
  }

  const requestShutdown = (): void => {
    if (shuttingDown) return
    shuttingDown = true
    options.log({ event: 'shutdown-requested' })
    shutdownListener?.()
  }

  const listening = new Promise<void>((resolve, reject) => {
    server = createServer((socket) => {
      const client: ClientConnection = new ClientConnection({
        socket,
        onFrame: handleFrame,
        onClose: (closed) => {
          clearHelloTimer(closed)
          clients.delete(closed)
        },
        onProtocolViolation: (violating, error) => {
          options.log({
            event: 'protocol-violation',
            code: error.code,
            message: error.message
          })
          violating.send({ type: 'response', id: 'frame', ok: false, error })
        }
      })
      clients.add(client)
      const timer = setTimeout(() => {
        if (!authenticatedClients.has(client)) {
          sendHelloFailure(client, {
            code: 'AUTH_FAILED',
            message: 'Hello handshake timed out'
          })
        }
      }, HELLO_TIMEOUT_MS)
      timer.unref?.()
      helloTimers.set(client, timer)
    })
    server.once('error', reject)
    server.listen(options.socketPath, () => {
      if (!isNamedPipe(options.socketPath)) {
        try {
          chmodSync(options.socketPath, 0o600)
        } catch {
          // verified by the caller through stat
        }
      }
      options.log({
        event: 'host-started',
        socket: options.socketPath,
        pid: hostPid
      })
      resolve()
    })
  })

  return {
    listening,
    broadcast,
    close: () =>
      new Promise<void>((resolve) => {
        for (const [client, timer] of helloTimers) {
          clearTimeout(timer)
          client.destroy()
        }
        helloTimers.clear()
        for (const client of clients) client.destroy()
        clients.clear()
        if (!server) {
          resolve()
          return
        }
        server.close(() => resolve())
        server = null
      }),
    connectedClients: () => clients.size,
    requestShutdown,
    onShutdownRequested: (listener) => {
      shutdownListener = listener
    }
  }
}
