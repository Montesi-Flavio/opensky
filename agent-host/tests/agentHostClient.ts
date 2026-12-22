import { connect, type Socket } from 'node:net'
import { parseHostServerFrame } from '../src/framing'
import {
  AGENT_HOST_PROTOCOL_VERSION,
  type HostServerMessage
} from '../src/protocol'

type Waiter = {
  predicate: (message: HostServerMessage) => boolean
  resolve: (message: HostServerMessage) => void
  reject: (error: Error) => void
  timer: NodeJS.Timeout
}

/**
 * Minimal test client for the local Agent Host NDJSON protocol.
 * Mirrors the production client's handshake and framing without adding a
 * production dependency on a TypeScript-side client.
 */
export class AgentHostTestClient {
  private socket: Socket | null = null
  private buffer = ''
  private messages: HostServerMessage[] = []
  private waiters: Waiter[] = []
  private nextId = 1
  private closed = false

  static async open(socketPath: string): Promise<AgentHostTestClient> {
    const client = new AgentHostTestClient()
    await client.connect(socketPath)
    return client
  }

  private connect(socketPath: string): Promise<void> {
    return new Promise((resolve, reject) => {
      const socket = connect(socketPath)
      this.socket = socket
      socket.setNoDelay(true)
      socket.once('error', (error) => reject(error))
      socket.once('connect', () => {
        socket.on('data', (chunk: Buffer | string) => this.onData(chunk.toString()))
        socket.on('close', () => this.finish())
        socket.on('error', () => this.finish())
        resolve()
      })
    })
  }

  private onData(chunk: string): void {
    this.buffer += chunk
    for (;;) {
      const index = this.buffer.indexOf('\n')
      if (index === -1) return
      const line = this.buffer.slice(0, index)
      this.buffer = this.buffer.slice(index + 1)
      if (line.trim().length === 0) continue
      const parsed = parseHostServerFrame(line)
      if (!parsed.ok) {
        this.rejectAll(new Error(`invalid server frame: ${parsed.error.message}`))
        continue
      }
      this.deliver(parsed.value)
    }
  }

  private deliver(message: HostServerMessage): void {
    for (let i = 0; i < this.waiters.length; i += 1) {
      const waiter = this.waiters[i]!
      if (!waiter.predicate(message)) continue
      this.waiters.splice(i, 1)
      clearTimeout(waiter.timer)
      waiter.resolve(message)
      return
    }
    this.messages.push(message)
  }

  private finish(): void {
    if (this.closed) return
    this.closed = true
    this.rejectAll(new Error('agent host connection closed'))
  }

  private rejectAll(error: Error): void {
    for (const waiter of this.waiters) {
      clearTimeout(waiter.timer)
      waiter.reject(error)
    }
    this.waiters = []
  }

  sendRaw(raw: string): void {
    this.socket?.write(raw)
  }

  send(message: unknown): void {
    this.socket?.write(`${JSON.stringify(message)}\n`)
  }

  async handshake(
    token: string,
    protocolVersion: number = AGENT_HOST_PROTOCOL_VERSION
  ): Promise<HostServerMessage> {
    this.send({
      type: 'hello',
      protocolVersion,
      token,
      clientId: `test-client-${String(process.pid)}`
    })
    return this.waitFor((message) => message.type === 'hello')
  }

  async request(method: string, params: unknown = {}): Promise<HostServerMessage> {
    const id = `req_${String(this.nextId++)}`
    this.send({ type: 'request', id, method, params })
    return this.waitFor(
      (message) => message.type === 'response' && message.id === id
    )
  }

  waitFor(
    predicate: (message: HostServerMessage) => boolean,
    timeoutMs = 5_000
  ): Promise<HostServerMessage> {
    const existing = this.messages.findIndex(predicate)
    if (existing >= 0) {
      const [message] = this.messages.splice(existing, 1)
      return Promise.resolve(message!)
    }
    return new Promise((resolve, reject) => {
      const waiter: Waiter = {
        predicate,
        resolve,
        reject,
        timer: setTimeout(() => {
          const index = this.waiters.indexOf(waiter)
          if (index >= 0) this.waiters.splice(index, 1)
          reject(new Error(`timed out waiting for host message (buffered=${String(this.messages.length)})`))
        }, timeoutMs)
      }
      waiter.timer.unref?.()
      this.waiters.push(waiter)
    })
  }

  takeMessages(): HostServerMessage[] {
    return this.messages.splice(0)
  }

  get destroyed(): boolean {
    return this.socket?.destroyed ?? true
  }

  close(): void {
    this.closed = true
    this.socket?.destroy()
    this.socket = null
  }
}
