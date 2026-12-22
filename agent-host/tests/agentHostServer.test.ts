import test, { afterEach } from 'node:test'
import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync, existsSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { AgentHostTestClient } from './agentHostClient'
import {
  AGENT_HOST_PROTOCOL_VERSION,
  type HostServerMessage,
  type SessionInfo
} from '../src/protocol'
import type { HarnessCommandOverride } from '../src/harnessCatalog'
import {
  startAgentHost,
  type RunningAgentHost
} from '../src/server'
import { profileSocketScope, type AgentHostPaths } from '../src/paths'

const FAKE_AGENT_SOURCE = `
const args = process.argv.slice(2);
let input = '';
process.stdin.setEncoding('utf8');
process.stdin.on('data', (chunk) => { input += chunk; });
process.stdin.on('end', () => {
  if (args.includes('--version')) {
    process.stdout.write('fake-claude 9.9.9\\n');
    return;
  }
  const prompt = input.trim();
  const resumeIndex = args.indexOf('--resume');
  const resume = resumeIndex >= 0 && args[resumeIndex + 1] ? args[resumeIndex + 1] : null;
  const sessionId = 'native_' + (resume ? resume.replace(/^native_/, '') : 'start');
  if (prompt === 'sleep') {
    process.stdout.write(JSON.stringify({ type: 'system', subtype: 'init', session_id: sessionId }) + '\\n');
    setInterval(() => {}, 1000);
    return;
  }
  if (prompt === 'fail') {
    process.stderr.write('fake failure\\n');
    process.exit(7);
  }
  process.stdout.write(JSON.stringify({ type: 'system', subtype: 'init', session_id: sessionId }) + '\\n');
  process.stdout.write(JSON.stringify({
    type: 'stream_event',
    event: { type: 'content_block_delta', delta: { type: 'text_delta', text: 'working ' } }
  }) + '\\n');
  process.stdout.write(JSON.stringify({
    type: 'result',
    result: 'done args=' + args.join(' ') + ' prompt=' + prompt,
    session_id: sessionId
  }) + '\\n');
});
`

const roots: string[] = []
const hosts: RunningAgentHost[] = []
const clients: AgentHostTestClient[] = []

afterEach(async () => {
  while (clients.length > 0) clients.pop()?.close()
  while (hosts.length > 0) {
    const host = hosts.pop()
    host?.stop()
    await host?.stopped
  }
  while (roots.length > 0) {
    rmSync(roots.pop()!, { recursive: true, force: true })
  }
})

function makeRoot(): string {
  const root = mkdtempSync(
    join(process.platform === 'darwin' ? '/tmp' : tmpdir(), 'dive-agent-host-test-')
  )
  roots.push(root)
  return root
}

function makePaths(root: string): AgentHostPaths {
  const dir = join(root, 'profile')
  mkdirSync(dir, { recursive: true })
  return {
    dir,
    socket:
      process.platform === 'win32'
        ? `\\\\.\\pipe\\icode-dive-agent-host-${profileSocketScope(dir)}`
        : join(dir, 'agent-host.sock'),
    token: join(dir, 'token'),
    meta: join(dir, 'meta.json'),
    log: join(dir, 'host.log')
  }
}

async function startTestHost(
  overrides?: Partial<Record<'claude' | 'codex' | 'opencode', HarnessCommandOverride>>
): Promise<{ host: RunningAgentHost; root: string }> {
  const root = makeRoot()
  const host = await startAgentHost({
    paths: makePaths(root),
    env: process.env,
    ...(overrides ? { harnessOverrides: overrides } : {})
  })
  hosts.push(host)
  return { host, root }
}

async function connect(host: RunningAgentHost): Promise<AgentHostTestClient> {
  const client = await AgentHostTestClient.open(host.paths.socket)
  clients.push(client)
  const hello = await client.handshake(host.token)
  assert.equal(hello.type, 'hello')
  if (hello.type !== 'hello') throw new Error('expected hello response')
  assert.equal(hello.ok, true)
  return client
}

function payloadOf(message: HostServerMessage): any {
  if (message.type !== 'response') throw new Error('expected response')
  if (!message.ok) throw new Error(`unexpected host error: ${message.error.message}`)
  return message.payload
}

function errorCodeOf(message: HostServerMessage): string {
  if (message.type !== 'response') throw new Error('expected response')
  if (message.ok) throw new Error('expected host error')
  return message.error.code
}

function waitForExit(
  client: AgentHostTestClient,
  sessionId: string,
  incarnationId: string
): Promise<Extract<HostServerMessage, { type: 'event'; event: 'exit' }>> {
  return client
    .waitFor(
      (message) =>
        message.type === 'event' &&
        message.event === 'exit' &&
        message.sessionId === sessionId &&
        message.incarnationId === incarnationId
    )
    .then((message) => {
      if (message.type !== 'event' || message.event !== 'exit') {
        throw new Error('unexpected message')
      }
      return message
    })
}

function fakeClaude(root: string): Partial<Record<'claude' | 'codex' | 'opencode', HarnessCommandOverride>> {
  const script = join(root, 'fake-claude.js')
  writeFileSync(script, FAKE_AGENT_SOURCE, 'utf8')
  return { claude: { command: process.execPath, prefixArgs: [script] } }
}

test('handshake authenticates token, checks version, and requires hello first', async () => {
  const { host } = await startTestHost()
  const bad = await AgentHostTestClient.open(host.paths.socket)
  clients.push(bad)
  const rejected = await bad.handshake('f'.repeat(64))
  assert.equal(rejected.type, 'hello')
  if (rejected.type === 'hello') {
    assert.equal(rejected.ok, false)
    if (!rejected.ok) assert.equal(rejected.error.code, 'AUTH_FAILED')
  }
  await new Promise((resolve) => setTimeout(resolve, 50))
  assert.equal(bad.destroyed, true)

  const old = await AgentHostTestClient.open(host.paths.socket)
  clients.push(old)
  const versionError = await old.handshake(host.token, 99)
  assert.equal(versionError.type, 'hello')
  if (versionError.type === 'hello' && !versionError.ok) {
    assert.equal(versionError.error.code, 'UNSUPPORTED_VERSION')
  }

  const raw = await AgentHostTestClient.open(host.paths.socket)
  clients.push(raw)
  raw.sendRaw(
    `${JSON.stringify({ type: 'request', id: 'early', method: 'ping', params: {} })}\n`
  )
  const beforeHello = await raw.waitFor(
    (message) => message.type === 'response' && message.id === 'early'
  )
  assert.equal(errorCodeOf(beforeHello), 'AUTH_FAILED')

  const client = await connect(host)
  const ping = payloadOf(await client.request('ping'))
  assert.equal(ping.hostPid, host.hostPid)
})

test('createOrAttach runs a harness, exposes events/snapshot, attaches and resumes', async () => {
  const root = makeRoot()
  const host = await startAgentHost({
    paths: makePaths(root),
    env: process.env,
    harnessOverrides: fakeClaude(root)
  })
  hosts.push(host)
  const client = await connect(host)
  const sessionId = 'ses_agent-1'
  const created = payloadOf(
    await client.request('createOrAttach', {
      sessionId,
      harness: 'claude',
      cwd: root,
      prompt: 'fix it',
      permissionMode: 'workspace_write'
    })
  )
  assert.equal(created.created, true)
  assert.equal(created.sessionId, sessionId)
  assert.equal(created.harness, 'claude')
  const incarnation = created.incarnationId as string
  const exit = await waitForExit(client, sessionId, incarnation)
  assert.equal(exit.status, 'completed')
  assert.equal(exit.exitCode, 0)

  const snapshot = payloadOf(await client.request('sessionSnapshot', { sessionId }))
  assert.equal(snapshot.status, 'completed')
  assert.equal(snapshot.nativeSessionId, 'native_start')
  const finalEvents = snapshot.snapshot.events.filter(
    (record: any) => record.payload.kind === 'text_final'
  )
  assert.equal(finalEvents.length, 1)
  const finalText = String(finalEvents[0].payload.text)
  assert.match(finalText, /done args=.*--permission-mode acceptEdits/)
  assert.match(finalText, /prompt=fix it/)

  const listed = payloadOf(await client.request('listSessions'))
  assert.equal(listed.liveSessions, 0)
  assert.equal(
    (listed.sessions as SessionInfo[]).some(
      (session) => session.sessionId === sessionId && session.incarnationId === incarnation
    ),
    true
  )

  const attached = payloadOf(
    await client.request('createOrAttach', {
      sessionId,
      harness: 'claude',
      cwd: root,
      attachOnly: true
    })
  )
  assert.equal(attached.created, false)
  assert.equal(attached.incarnationId, incarnation)
  assert.equal(attached.snapshot.events.length, snapshot.snapshot.events.length)

  const resumed = payloadOf(
    await client.request('createOrAttach', {
      sessionId,
      harness: 'claude',
      cwd: root,
      prompt: 'again',
      resumeSessionId: 'native_start'
    })
  )
  assert.equal(resumed.created, true)
  assert.notEqual(resumed.incarnationId, incarnation)
  await waitForExit(client, sessionId, resumed.incarnationId as string)
  const resumedSnapshot = payloadOf(
    await client.request('sessionSnapshot', { sessionId })
  )
  assert.equal(resumedSnapshot.nativeSessionId, 'native_start')
  const resumedFinal = resumedSnapshot.snapshot.events.find(
    (record: any) => record.payload.kind === 'text_final'
  )
  assert.match(String(resumedFinal?.payload.text), /--resume native_start/)
  assert.match(String(resumedFinal?.payload.text), /prompt=again/)
})

test('live sessions attach idempotently and reject stale incarnations on kill', async () => {
  const root = makeRoot()
  const host = await startAgentHost({
    paths: makePaths(root),
    env: process.env,
    harnessOverrides: fakeClaude(root)
  })
  hosts.push(host)
  const client = await connect(host)
  const sessionId = 'ses_live-1'
  const created = payloadOf(
    await client.request('createOrAttach', {
      sessionId,
      harness: 'claude',
      cwd: root,
      prompt: 'sleep'
    })
  )
  assert.equal(created.status, 'live')
  const incarnation = created.incarnationId as string
  await client.waitFor(
    (message) =>
      message.type === 'event' &&
      message.event === 'spawned' &&
      message.sessionId === sessionId &&
      message.incarnationId === incarnation
  )

  const attached = payloadOf(
    await client.request('createOrAttach', {
      sessionId,
      harness: 'claude',
      cwd: root,
      attachOnly: true
    })
  )
  assert.equal(attached.created, false)
  assert.equal(attached.incarnationId, incarnation)

  const livePrompt = await client.request('createOrAttach', {
    sessionId,
    harness: 'claude',
    cwd: root,
    prompt: 'second turn while live'
  })
  assert.equal(errorCodeOf(livePrompt), 'SESSION_LIVE')

  const idle = payloadOf(await client.request('shutdownIfIdle'))
  assert.equal(idle.shutdown, false)
  assert.equal(idle.reason, 'live_sessions')

  const stale = await client.request('kill', {
    sessionId,
    incarnationId: 'deadbeef'
  })
  assert.equal(errorCodeOf(stale), 'STALE_INCARNATION')

  const killed = payloadOf(
    await client.request('kill', { sessionId, incarnationId: incarnation })
  )
  assert.equal(killed.signaled, true)
  const exit = await waitForExit(client, sessionId, incarnation)
  assert.equal(exit.status, 'cancelled')
  assert.equal(exit.requested, true)
  const cancelled = payloadOf(await client.request('sessionSnapshot', { sessionId }))
  assert.equal(cancelled.status, 'cancelled')

  const restarted = payloadOf(
    await client.request('createOrAttach', {
      sessionId,
      harness: 'claude',
      cwd: root,
      prompt: 'quick'
    })
  )
  assert.equal(restarted.created, true)
  assert.notEqual(restarted.incarnationId, incarnation)
  await waitForExit(client, sessionId, restarted.incarnationId as string)
  const staleAfterRestart = await client.request('kill', {
    sessionId,
    incarnationId: incarnation
  })
  assert.equal(errorCodeOf(staleAfterRestart), 'STALE_INCARNATION')
})

test('failed harness exits surface stderr and exit code', async () => {
  const root = makeRoot()
  const host = await startAgentHost({
    paths: makePaths(root),
    env: process.env,
    harnessOverrides: fakeClaude(root)
  })
  hosts.push(host)
  const client = await connect(host)
  const sessionId = 'ses_fail-1'
  const created = payloadOf(
    await client.request('createOrAttach', {
      sessionId,
      harness: 'claude',
      cwd: root,
      prompt: 'fail'
    })
  )
  const exit = await waitForExit(client, sessionId, created.incarnationId as string)
  assert.equal(exit.status, 'failed')
  assert.equal(exit.exitCode, 7)
  const snapshot = payloadOf(await client.request('sessionSnapshot', { sessionId }))
  assert.equal(snapshot.status, 'failed')
  assert.match(String(snapshot.error), /fake failure/)
})

test('harness list and detection report availability and version', async () => {
  const root = makeRoot()
  const fake = fakeClaude(root)
  const host = await startAgentHost({
    paths: makePaths(root),
    env: process.env,
    harnessOverrides: fake
  })
  hosts.push(host)
  const client = await connect(host)
  const listed = payloadOf(await client.request('listHarnesses'))
  assert.deepEqual(
    (listed.harnesses as Array<{ id: string }>).map((harness) => harness.id),
    ['claude', 'codex', 'opencode', 'gemini', 'qwen', 'cursor']
  )
  const detected = payloadOf(
    await client.request('detectHarnesses', { harness: 'claude' })
  )
  assert.equal(detected.results.length, 1)
  assert.equal(detected.results[0].status, 'available')
  assert.equal(detected.results[0].command, process.execPath)
  assert.equal(detected.results[0].version, '9.9.9')
})

test('validation rejects malformed calls and idle host shuts down cleanly', async () => {
  const root = makeRoot()
  const host = await startAgentHost({
    paths: makePaths(root),
    env: process.env,
    harnessOverrides: fakeClaude(root)
  })
  hosts.push(host)
  const client = await connect(host)
  const missingPrompt = await client.request('createOrAttach', {
    sessionId: 'ses_bad-1',
    harness: 'claude',
    cwd: root
  })
  assert.equal(errorCodeOf(missingPrompt), 'BAD_REQUEST')
  const relative = await client.request('createOrAttach', {
    sessionId: 'ses_bad-2',
    harness: 'claude',
    cwd: 'relative/path',
    prompt: 'x'
  })
  assert.equal(errorCodeOf(relative), 'BAD_REQUEST')
  const unknownMethod = await client.request('exec', { command: 'rm' })
  assert.equal(errorCodeOf(unknownMethod), 'BAD_REQUEST')
  const missingSession = await client.request('sessionSnapshot', {
    sessionId: 'ses_absent-1'
  })
  assert.equal(errorCodeOf(missingSession), 'SESSION_NOT_FOUND')

  const idle = payloadOf(await client.request('shutdownIfIdle'))
  assert.equal(idle.shutdown, true)
  await host.stopped
  assert.equal(existsSync(host.paths.socket), false)
  assert.equal(existsSync(host.paths.token), false)
  assert.equal(existsSync(host.paths.meta), false)
  assert.equal(AGENT_HOST_PROTOCOL_VERSION, 2)
})
