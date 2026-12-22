import { HostOperationError } from '../errors'
import type { AgentEventPayload, PermissionMode } from '../protocol'
import type { HarnessAdapter, HarnessParser } from './types'
import { asRecord, observeNativeSession, stringField } from './util'

const GEMINI_MODES: PermissionMode[] = ['read_only', 'workspace_write', 'unattended']

function approvalModeFor(mode: PermissionMode): string {
  switch (mode) {
    case 'read_only':
      return 'plan'
    case 'workspace_write':
      return 'auto_edit'
    case 'unattended':
      return 'yolo'
    default:
      throw new HostOperationError(
        'UNSUPPORTED_PERMISSION_MODE',
        `Gemini CLI does not support permission mode "${mode}"`
      )
  }
}

function geminiArgs(
  mode: PermissionMode,
  resumeSessionId: string | null,
  prompt?: string
): string[] {
  const args = ['--output-format', 'stream-json', '--approval-mode', approvalModeFor(mode)]
  if (resumeSessionId !== null) args.push('--resume', resumeSessionId)
  if (prompt !== undefined) args.push('-p', prompt)
  return args
}

function createGeminiParser(): HarnessParser {
  let sawJson = false
  let nativeSessionId: string | null = null
  let messageText = ''
  let finalText: string | null = null
  let error: string | null = null
  let emittedFinal = false
  let emittedError = false
  const plain: string[] = []

  return {
    pushLine(line: string): AgentEventPayload[] {
      const trimmed = line.trim()
      if (trimmed.length === 0) return []
      if (!trimmed.startsWith('{')) {
        plain.push(line.replace(/\s+$/u, ''))
        return []
      }
      let value: unknown
      try {
        value = JSON.parse(trimmed) as unknown
      } catch {
        plain.push(line.replace(/\s+$/u, ''))
        return []
      }
      const event = asRecord(value)
      if (!event) return []
      sawJson = true
      const out: AgentEventPayload[] = []
      nativeSessionId = observeNativeSession(nativeSessionId, out, event.session_id)
      nativeSessionId = observeNativeSession(nativeSessionId, out, event.sessionId)
      const type = stringField(event, 'type')
      if (type === 'message') {
        const role = stringField(event, 'role')
        if (role === 'user') return out
        const text =
          stringField(event, 'content') ??
          stringField(event, 'text') ??
          stringField(event, 'delta') ??
          stringField(asRecord(event.message), 'content')
        if (text && text.length > 0) {
          messageText += text
          out.push({ kind: 'text_delta', text })
        }
        return out
      }
      if (type === 'tool_use') {
        const name = stringField(event, 'tool_name') ?? stringField(event, 'name')
        if (name) out.push({ kind: 'tool', name: name.slice(0, 200) })
        return out
      }
      if (type === 'tool_result') {
        const name = stringField(event, 'tool_name') ?? stringField(event, 'name')
        if (name) out.push({ kind: 'tool', name: name.slice(0, 200) })
        return out
      }
      if (type === 'error') {
        const message =
          stringField(event, 'message') ??
          stringField(asRecord(event.error), 'message') ??
          'Gemini CLI reported an error.'
        error = message
        if (!emittedError) {
          emittedError = true
          out.push({ kind: 'error', detail: error.slice(0, 4_000) })
        }
        return out
      }
      if (type === 'result') {
        const status = stringField(event, 'status')
        const resultText =
          stringField(event, 'response') ??
          stringField(event, 'result') ??
          stringField(event, 'text') ??
          messageText
        const isError = event.is_error === true || status === 'error' || status === 'failed'
        if (isError) {
          error = resultText.trim().length > 0 ? resultText.trim() : 'Gemini CLI reported an error.'
          if (!emittedError) {
            emittedError = true
            out.push({ kind: 'error', detail: error.slice(0, 4_000) })
          }
          return out
        }
        finalText = resultText
        emittedFinal = true
        out.push({ kind: 'text_final', text: resultText })
        return out
      }
      return out
    },
    finish() {
      const events: AgentEventPayload[] = []
      if (error !== null) {
        if (!emittedError) events.push({ kind: 'error', detail: error.slice(0, 4_000) })
        return { events, finalText, error, nativeSessionId }
      }
      if (finalText === null) {
        if (messageText.length > 0) {
          finalText = messageText
          if (!emittedFinal) events.push({ kind: 'text_final', text: finalText })
        } else if (!sawJson && plain.length > 0) {
          finalText = plain.join('\n')
          events.push({ kind: 'text_final', text: finalText })
        } else if (sawJson) {
          error = 'Gemini CLI returned no result event'
          events.push({ kind: 'error', detail: error })
        }
      }
      return { events, finalText, error, nativeSessionId }
    }
  }
}

export const geminiAdapter: HarnessAdapter = {
  id: 'gemini',
  label: 'Gemini CLI',
  command: 'gemini',
  aliases: [],
  versionArgs: ['--version'],
  tier: 'structured',
  capabilities: {
    promptInput: 'argv',
    streaming: true,
    toolEvents: true,
    resume: 'explicit',
    permissionModes: GEMINI_MODES,
    cancel: 'process-tree'
  },
  buildArgs: ({ mode, resumeSessionId, prompt }) => geminiArgs(mode, resumeSessionId, prompt),
  createParser: createGeminiParser
}
