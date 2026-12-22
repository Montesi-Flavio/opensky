import test from 'node:test'
import assert from 'node:assert/strict'
import { parseHostClientFrame, parseHostServerFrame } from '../src/framing'
import {
  AGENT_HOST_PROTOCOL_VERSION,
  MAX_FRAME_BYTES,
  checkHelloProtocolVersion
} from '../src/protocol'
import {
  buildHarnessArgs,
  createHarnessParser,
  findExecutable,
  listHarnessSummaries
} from '../src/harnessCatalog'
import {
  agentHostPathsFromEnv,
  agentHostSocketPath,
  modeOf,
  prepareHostDirectory,
  writeToken
} from '../src/paths'
import { mkdtempSync, mkdirSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { commandForSpawn } from '../src/winSpawn'

test('harness argv contracts cover fresh, resume and permission modes', () => {
  const claudePlan = buildHarnessArgs('claude', 'read_only')
  assert.ok(claudePlan.includes('-p'))
  assert.ok(claudePlan.includes('stream-json'))
  assert.ok(claudePlan.includes('--permission-mode'))
  assert.ok(claudePlan.includes('plan'))
  assert.ok(!claudePlan.includes('--dangerously-skip-permissions'))
  const claude = buildHarnessArgs('claude', 'workspace_write')
  assert.ok(claude.includes('acceptEdits'))
  const claudeUnattended = buildHarnessArgs('claude', 'unattended')
  assert.ok(claudeUnattended.includes('--dangerously-skip-permissions'))
  const claudeResume = buildHarnessArgs('claude', 'workspace_write', 'native_123')
  assert.deepEqual(claudeResume.slice(0, 3), ['-p', '--resume', 'native_123'])

  const codexDefault = buildHarnessArgs('codex', 'read_only')
  assert.ok(codexDefault.includes('exec'))
  assert.ok(codexDefault.includes('--json'))
  assert.ok(codexDefault.includes('--skip-git-repo-check'))
  assert.ok(codexDefault.includes('read-only'))
  const codexWrite = buildHarnessArgs('codex', 'workspace_write')
  assert.ok(codexWrite.includes('workspace-write'))
  assert.ok(!codexWrite.includes('--approve-for-me'))
  const codexUnattended = buildHarnessArgs('codex', 'unattended')
  assert.ok(codexUnattended.includes('workspace-write'))
  assert.ok(codexUnattended.includes('--approve-for-me'))
  const codexResume = buildHarnessArgs('codex', 'read_only', 'native_123')
  assert.ok(codexResume.includes('resume'))
  assert.ok(codexResume.includes('native_123'))
  assert.ok(codexResume.some((arg) => arg.includes('sandbox_mode="read-only"')))

  const opencodeDefault = buildHarnessArgs('opencode', 'workspace_write')
  assert.ok(opencodeDefault.includes('run'))
  assert.ok(opencodeDefault.includes('--format'))
  assert.ok(!opencodeDefault.includes('--auto'))
  const opencodeUnattended = buildHarnessArgs('opencode', 'unattended')
  assert.ok(opencodeUnattended.includes('--auto'))
  const opencodeResume = buildHarnessArgs('opencode', 'workspace_write', 'native_123', 'fix it')
  assert.ok(opencodeResume.includes('--session'))
  assert.ok(opencodeResume.includes('native_123'))
  assert.equal(opencodeResume[opencodeResume.length - 1], 'fix it')
  assert.throws(() => buildHarnessArgs('opencode', 'read_only'), /does not support permission mode/)

  assert.deepEqual(
    listHarnessSummaries().map((harness) => harness.id),
    ['claude', 'codex', 'opencode', 'gemini', 'qwen', 'cursor']
  )
  const claudeSummary = listHarnessSummaries().find((harness) => harness.id === 'claude')
  assert.equal(claudeSummary?.tier, 'structured')
  assert.deepEqual(claudeSummary?.capabilities.permissionModes, [
    'read_only',
    'workspace_write',
    'unattended'
  ])
  assert.equal(claudeSummary?.capabilities.resume, 'explicit')
})

test('Gemini, Qwen and Cursor adapters expose structured argv and parsers', () => {
  const geminiPlan = buildHarnessArgs('gemini', 'read_only', 'native_g', 'review the diff')
  assert.ok(geminiPlan.includes('--approval-mode'))
  assert.ok(geminiPlan.includes('plan'))
  assert.ok(geminiPlan.includes('--resume'))
  assert.ok(geminiPlan.includes('native_g'))
  assert.ok(geminiPlan.includes('-p'))
  assert.ok(geminiPlan.includes('review the diff'))
  const geminiParser = createHarnessParser('gemini')
  assert.deepEqual(geminiParser.pushLine('{"type":"init","session_id":"gem_1"}'), [
    { kind: 'native_session', nativeSessionId: 'gem_1' }
  ])
  assert.deepEqual(geminiParser.pushLine('{"type":"message","role":"assistant","content":"hi"}'), [
    { kind: 'text_delta', text: 'hi' }
  ])
  assert.deepEqual(geminiParser.pushLine('{"type":"tool_use","tool_name":"read_file"}'), [
    { kind: 'tool', name: 'read_file' }
  ])
  assert.deepEqual(geminiParser.pushLine('{"type":"result","status":"success","response":"done"}'), [
    { kind: 'text_final', text: 'done' }
  ])
  const geminiFinished = geminiParser.finish()
  assert.equal(geminiFinished.nativeSessionId, 'gem_1')
  assert.equal(geminiFinished.finalText, 'done')

  const qwenArgs = buildHarnessArgs('qwen', 'workspace_write', 'qwen_1')
  assert.ok(qwenArgs.includes('stream-json'))
  assert.ok(qwenArgs.includes('auto-edit'))
  assert.ok(qwenArgs.includes('--resume'))
  assert.ok(qwenArgs.includes('qwen_1'))
  const qwenParser = createHarnessParser('qwen')
  assert.deepEqual(
    qwenParser.pushLine('{"type":"system","subtype":"session_start","session_id":"qwen_1"}'),
    [{ kind: 'native_session', nativeSessionId: 'qwen_1' }]
  )
  assert.deepEqual(
    qwenParser.pushLine(
      '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"ok"}}}'
    ),
    [{ kind: 'text_delta', text: 'ok' }]
  )
  assert.deepEqual(qwenParser.pushLine('{"type":"result","subtype":"success","result":"all done"}'), [
    { kind: 'text_final', text: 'all done' }
  ])
  const qwenFinished = qwenParser.finish()
  assert.equal(qwenFinished.finalText, 'all done')
  assert.equal(qwenFinished.nativeSessionId, 'qwen_1')

  const cursorArgs = buildHarnessArgs('cursor', 'read_only', 'cur_1', 'fix it')
  assert.ok(cursorArgs.includes('--trust'))
  assert.ok(cursorArgs.includes('stream-json'))
  assert.ok(cursorArgs.includes('plan'))
  assert.ok(cursorArgs.includes('--resume'))
  assert.equal(cursorArgs[cursorArgs.length - 1], 'fix it')
  assert.throws(() => buildHarnessArgs('cursor', 'unattended'), /does not support/)
  const cursorParser = createHarnessParser('cursor')
  assert.deepEqual(
    cursorParser.pushLine('{"type":"system","subtype":"init","session_id":"cur_1"}'),
    [{ kind: 'native_session', nativeSessionId: 'cur_1' }]
  )
  assert.deepEqual(
    cursorParser.pushLine(
      '{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"working"}]}}'
    ),
    []
  )
  assert.deepEqual(cursorParser.pushLine('{"type":"result","subtype":"success","result":"fixed"}'), [
    { kind: 'text_final', text: 'fixed' }
  ])
  const cursorFinished = cursorParser.finish()
  assert.equal(cursorFinished.finalText, 'fixed')
  assert.equal(cursorFinished.nativeSessionId, 'cur_1')
})

test('Claude stream parser extracts native session, deltas, final text and errors', () => {
  const parser = createHarnessParser('claude')
  assert.deepEqual(parser.pushLine('{"type":"system","subtype":"init","session_id":"native_1"}'), [
    { kind: 'native_session', nativeSessionId: 'native_1' }
  ])
  assert.deepEqual(
    parser.pushLine(
      '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"hi"}}}'
    ),
    [{ kind: 'text_delta', text: 'hi' }]
  )
  const final = parser.pushLine('{"type":"result","result":"done"}')
  assert.deepEqual(final, [{ kind: 'text_final', text: 'done' }])
  const finished = parser.finish()
  assert.equal(finished.finalText, 'done')
  assert.equal(finished.error, null)
  assert.equal(finished.nativeSessionId, 'native_1')

  const errorParser = createHarnessParser('claude')
  errorParser.pushLine('{"type":"result","is_error":true,"result":"denied"}')
  assert.equal(errorParser.finish().error, 'denied')

  const emptyParser = createHarnessParser('claude')
  emptyParser.pushLine('{"type":"system","subtype":"init"}')
  assert.match(emptyParser.finish().error ?? '', /no result event/)
})

test('Codex JSONL parser extracts thread id, agent message and failures', () => {
  const parser = createHarnessParser('codex')
  assert.deepEqual(parser.pushLine('{"type":"thread.started","thread_id":"thread_1"}'), [
    { kind: 'native_session', nativeSessionId: 'thread_1' }
  ])
  const final = parser.pushLine(
    '{"type":"item.completed","item":{"type":"agent_message","text":"codex done"}}'
  )
  assert.deepEqual(final, [{ kind: 'text_final', text: 'codex done' }])
  const finished = parser.finish()
  assert.equal(finished.finalText, 'codex done')
  assert.equal(finished.nativeSessionId, 'thread_1')

  const failed = createHarnessParser('codex')
  const events = failed.pushLine('{"type":"turn.failed","error":{"message":"quota exhausted"}}')
  assert.equal(events[0]?.kind, 'error')
  assert.equal(failed.finish().error, 'quota exhausted')
})

test('OpenCode JSON parser joins text parts and surfaces errors', () => {
  const parser = createHarnessParser('opencode')
  parser.pushLine('{"type":"step_start","sessionID":"ses_native_1"}')
  parser.pushLine('{"type":"text","part":{"id":"a","text":"first"}}')
  parser.pushLine('{"type":"text","part":{"id":"a","text":"final"}}')
  const finished = parser.finish()
  assert.equal(finished.finalText, 'final')
  assert.equal(finished.nativeSessionId, 'ses_native_1')

  const errorParser = createHarnessParser('opencode')
  errorParser.pushLine('{"type":"error","error":{"data":{"message":"opencode failed"}}}')
  assert.equal(errorParser.finish().error, 'opencode failed')

  const invalidParser = createHarnessParser('opencode')
  const invalid = invalidParser.pushLine('not json')
  assert.equal(invalid[0]?.kind, 'error')
  assert.match(invalidParser.finish().error ?? '', /invalid JSON/)
})

test('host framing validates envelopes, methods, identity separation and frame size', () => {
  const hello = parseHostClientFrame(
    JSON.stringify({
      type: 'hello',
      protocolVersion: AGENT_HOST_PROTOCOL_VERSION,
      token: 't',
      clientId: 'client_1'
    })
  )
  assert.equal(hello.ok, true)

  const unknown = parseHostClientFrame(
    JSON.stringify({ type: 'request', id: 'r1', method: 'exec', params: {} })
  )
  assert.equal(unknown.ok, false)
  if (!unknown.ok) assert.match(unknown.error.message, /Unsupported request method/)

  const sameIds = parseHostServerFrame(
    JSON.stringify({
      type: 'event',
      event: 'spawned',
      sessionId: 'same-id-1234',
      incarnationId: 'same-id-1234',
      pid: 1
    })
  )
  assert.equal(sameIds.ok, false)

  const tooLarge = parseHostClientFrame('x'.repeat(MAX_FRAME_BYTES + 1))
  assert.equal(tooLarge.ok, false)
  if (!tooLarge.ok) {
    assert.equal(tooLarge.error.code, 'FRAME_TOO_LARGE')
    assert.equal(tooLarge.error.fatal, true)
  }

  const serverEvent = parseHostServerFrame(
    JSON.stringify({
      type: 'event',
      event: 'agent-event',
      sessionId: 'ses_1',
      incarnationId: 'inc_12345678',
      seq: 0,
      payload: { kind: 'text_final', text: 'done' }
    })
  )
  assert.equal(serverEvent.ok, true)

  const version = checkHelloProtocolVersion({ protocolVersion: 99 })
  assert.equal(version?.code, 'UNSUPPORTED_VERSION')
})

test('host paths are profile-scoped and private', () => {
  const root = mkdtempSync(join(process.platform === 'darwin' ? '/tmp' : tmpdir(), 'dive-host-paths-'))
  try {
    const runtime = join(root, 'runtime')
    mkdirSync(runtime, { recursive: true })
    const alpha = join(root, 'alpha')
    const beta = join(root, 'beta')
    const first = agentHostSocketPath({
      profileDir: alpha,
      env: { XDG_RUNTIME_DIR: runtime }
    })
    const second = agentHostSocketPath({
      profileDir: beta,
      env: { XDG_RUNTIME_DIR: runtime }
    })
    assert.notEqual(first, second)
    if (process.platform === 'win32') {
      assert.ok(first.startsWith('\\\\.\\pipe\\icode-dive-agent-host-'))
    } else {
      assert.ok(first.startsWith(join(runtime, 'icode-dive')))
    }

    const explicit = agentHostPathsFromEnv({
      ICODE_DIVE_AGENT_HOST_DIR: alpha,
      ICODE_DIVE_AGENT_HOST_SOCKET: join(root, 'explicit.sock')
    })
    assert.equal(explicit.socket, join(root, 'explicit.sock'))

    const shortPaths = agentHostPathsFromEnv({ ICODE_DIVE_AGENT_HOST_DIR: alpha })
    prepareHostDirectory(shortPaths)
    if (process.platform !== 'win32') {
      assert.equal(modeOf(shortPaths.dir), '700')
    }
    const token = writeToken(shortPaths.token)
    assert.match(token, /^[0-9a-f]{64}$/)
    if (process.platform !== 'win32') {
      assert.equal(modeOf(shortPaths.token), '600')
    }

    if (process.platform !== 'win32') {
      const longProfile = join(root, 'p'.repeat(120))
      const fallback = agentHostSocketPath({ profileDir: longProfile, env: {} })
      assert.ok(Buffer.byteLength(fallback) <= 100)
    }
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('findExecutable resolves PATH entries and skips regular non-executable files', () => {
  const root = mkdtempSync(join(process.platform === 'darwin' ? '/tmp' : tmpdir(), 'dive-host-exe-'))
  try {
    if (process.platform === 'win32') {
      const file = join(root, 'faketool.cmd')
      writeFileSync(file, '@echo off\r\n')
      const found = findExecutable('faketool', { PATH: root, PATHEXT: '.CMD' }, 'win32')
      assert.equal(found?.toLowerCase(), file.toLowerCase())
      return
    }
    const file = join(root, 'faketool')
    writeFileSync(file, '#!/bin/sh\necho ok\n', { mode: 0o755 })
    const found = findExecutable('faketool', { PATH: root }, 'linux')
    assert.equal(found, file)
    assert.equal(findExecutable('faketool', { PATH: root }, 'win32'), null)
    const stat = statSync(file)
    assert.ok((stat.mode & 0o111) !== 0)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('commandForSpawn routes Windows cmd shims through cmd.exe', () => {
  const inv = commandForSpawn(
    'C:\\Tools\\claude.cmd',
    ['--version'],
    { ComSpec: 'C:\\Windows\\System32\\cmd.exe' },
    'win32'
  )
  assert.equal(inv.command, 'C:\\Windows\\System32\\cmd.exe')
  assert.deepEqual(inv.args, ['/d', '/s', '/c', '"C:\\Tools\\claude.cmd --version"'])
  assert.equal(inv.windowsVerbatimArguments, true)

  const quoted = commandForSpawn(
    'C:\\Program Files\\tool.cmd',
    ['--prompt', 'hello world'],
    { SystemRoot: 'C:\\Windows' },
    'win32'
  )
  assert.equal(quoted.command, 'C:\\Windows\\System32\\cmd.exe')
  assert.deepEqual(quoted.args, [
    '/d',
    '/s',
    '/c',
    '""C:\\Program Files\\tool.cmd" --prompt "hello world""'
  ])

  const direct = commandForSpawn('/usr/bin/claude', ['--version'], {}, 'linux')
  assert.deepEqual(direct, { command: '/usr/bin/claude', args: ['--version'] })
})
