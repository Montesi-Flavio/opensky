import { HostOperationError } from '../errors'
import type { AgentEventPayload, PermissionMode } from '../protocol'
import type { HarnessAdapter, HarnessParser } from './types'
import { asRecord, observeNativeSession, stringField, textFromContentBlocks } from './util'

const CURSOR_MODES: PermissionMode[] = ['read_only', 'workspace_write']

function cursorArgs(
  mode: PermissionMode,
  resumeSessionId: string | null,
  prompt?: string
): string[] {
  if (!CURSOR_MODES.includes(mode)) {
    throw new HostOperationError(
      'UNSUPPORTED_PERMISSION_MODE',
      `Cursor CLI does not support permission mode "${mode}"`
    )
  }
  const args = [
    '--print',
    '--output-format',
    'stream-json',
    '--trust',
    '--mode',
    mode === 'read_only' ? 'plan' : 'agent'
  ]
  if (resumeSessionId !== null) args.push('--resume', resumeSessionId)
  if (prompt !== undefined) args.push(prompt)
  return args
}

function createCursorParser(): HarnessParser {
  let sawJson = false
  let nativeSessionId: string | null = null
  let assistantText = ''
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
      if (type === 'assistant') {
        const message = asRecord(event.message)
        const text = textFromContentBlocks(message?.content)
        if (text) {
          assistantText += text
          if (event.timestamp_ms !== undefined) {
            out.push({ kind: 'text_delta', text })
          }
        }
        return out
      }
      if (type === 'tool_call') {
        const toolCall = asRecord(event.tool_call)
        const firstKey = toolCall ? Object.keys(toolCall)[0] : undefined
        const name =
          stringField(event, 'name') ??
          stringField(toolCall, 'name') ??
          (firstKey ? firstKey.replace(/ToolCall$/u, '') : null)
        if (name) out.push({ kind: 'tool', name: name.slice(0, 200) })
        return out
      }
      if (type === 'error') {
        const message =
          stringField(event, 'message') ??
          stringField(asRecord(event.error), 'message') ??
          'Cursor CLI reported an error.'
        error = message
        if (!emittedError) {
          emittedError = true
          out.push({ kind: 'error', detail: error.slice(0, 4_000) })
        }
        return out
      }
      if (type === 'result') {
        const resultText =
          stringField(event, 'result') ??
          stringField(event, 'text') ??
          (assistantText.trim().length > 0 ? assistantText : '')
        const isError = event.is_error === true || stringField(event, 'subtype') === 'error'
        if (isError) {
          error = resultText.trim().length > 0 ? resultText.trim() : 'Cursor CLI reported an error.'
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
        if (assistantText.trim().length > 0) {
          finalText = assistantText
          if (!emittedFinal) events.push({ kind: 'text_final', text: finalText })
        } else if (!sawJson && plain.length > 0) {
          finalText = plain.join('\n')
          events.push({ kind: 'text_final', text: finalText })
        } else if (sawJson) {
          error = 'Cursor CLI returned no result event'
          events.push({ kind: 'error', detail: error })
        }
      }
      return { events, finalText, error, nativeSessionId }
    }
  }
}

export const cursorAdapter: HarnessAdapter = {
  id: 'cursor',
  label: 'Cursor',
  command: 'cursor-agent',
  aliases: [],
  versionArgs: ['--version'],
  tier: 'structured',
  capabilities: {
    promptInput: 'argv',
    streaming: true,
    toolEvents: true,
    resume: 'explicit',
    permissionModes: CURSOR_MODES,
    cancel: 'process-tree'
  },
  buildArgs: ({ mode, resumeSessionId, prompt }) => cursorArgs(mode, resumeSessionId, prompt),
  createParser: createCursorParser
}
