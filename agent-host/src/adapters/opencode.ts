import { HostOperationError } from '../errors'
import type { AgentEventPayload, PermissionMode } from '../protocol'
import type { HarnessAdapter, HarnessParser } from './types'
import { asRecord, observeNativeSession, stringField } from './util'

const OPENCODE_MODES: PermissionMode[] = ['workspace_write', 'unattended']

function opencodeArgs(
  mode: PermissionMode,
  resumeSessionId: string | null,
  prompt?: string
): string[] {
  if (!OPENCODE_MODES.includes(mode)) {
    throw new HostOperationError(
      'UNSUPPORTED_PERMISSION_MODE',
      `OpenCode does not support permission mode "${mode}"`
    )
  }
  const args = ['run']
  if (resumeSessionId !== null) args.push('--session', resumeSessionId)
  args.push('--format', 'json', '--agent', 'build')
  if (mode === 'unattended') args.push('--auto')
  // opencode run takes the message as positional arguments and does not
  // consume the prompt from stdin when no message is present.
  if (prompt !== undefined) args.push(prompt)
  return args
}

function createOpencodeParser(): HarnessParser {
  let sawEvent = false
  let error: string | null = null
  let nativeSessionId: string | null = null
  let emittedError = false
  let parts: string[] = []
  let indexByID = new Map<string, number>()

  return {
    pushLine(line: string): AgentEventPayload[] {
      const trimmed = line.trim()
      if (trimmed.length === 0) return []
      let value: unknown
      try {
        value = JSON.parse(trimmed) as unknown
      } catch {
        error = 'OpenCode returned invalid JSON events'
        if (!emittedError) {
          emittedError = true
          return [{ kind: 'error', detail: error }]
        }
        return []
      }
      const event = asRecord(value)
      if (!event) return []
      sawEvent = true
      const out: AgentEventPayload[] = []
      nativeSessionId = observeNativeSession(nativeSessionId, out, event.sessionID)
      const session = asRecord(event.session)
      nativeSessionId = observeNativeSession(nativeSessionId, out, session?.id)
      const part = asRecord(event.part)
      nativeSessionId = observeNativeSession(nativeSessionId, out, part?.sessionID)
      const type = stringField(event, 'type')
      if (type === 'step_start') {
        parts = []
        indexByID = new Map()
        return out
      }
      if (type === 'error') {
        const failure = asRecord(event.error)
        const data = asRecord(failure?.data)
        error =
          stringField(data, 'message') ??
          stringField(failure, 'message') ??
          stringField(failure, 'name') ??
          'OpenCode reported an error.'
        if (!emittedError) {
          emittedError = true
          out.push({ kind: 'error', detail: error.slice(0, 4_000) })
        }
        return out
      }
      if (type === 'text' && part) {
        const text = stringField(part, 'text')
        const id = stringField(part, 'id')
        if (text !== null) {
          if (id !== null) {
            const existing = indexByID.get(id)
            if (existing !== undefined) parts[existing] = text
            else {
              indexByID.set(id, parts.length)
              parts.push(text)
            }
          } else {
            parts.push(text)
          }
        }
      }
      return out
    },
    finish() {
      const events: AgentEventPayload[] = []
      if (error !== null) {
        if (!emittedError) events.push({ kind: 'error', detail: error.slice(0, 4_000) })
        return { events, finalText: null, error, nativeSessionId }
      }
      const text = parts.join('\n')
      if (text.length > 0) {
        events.push({ kind: 'text_final', text })
        return { events, finalText: text, error: null, nativeSessionId }
      }
      if (!sawEvent) return { events, finalText: null, error: null, nativeSessionId }
      return { events, finalText: null, error: null, nativeSessionId }
    }
  }
}

export const opencodeAdapter: HarnessAdapter = {
  id: 'opencode',
  label: 'OpenCode',
  command: 'opencode',
  aliases: [],
  versionArgs: ['--version'],
  tier: 'structured',
  capabilities: {
    promptInput: 'argv',
    streaming: false,
    toolEvents: false,
    resume: 'explicit',
    permissionModes: OPENCODE_MODES,
    cancel: 'process-tree'
  },
  buildArgs: ({ mode, resumeSessionId, prompt }) =>
    opencodeArgs(mode, resumeSessionId, prompt),
  createParser: createOpencodeParser
}
