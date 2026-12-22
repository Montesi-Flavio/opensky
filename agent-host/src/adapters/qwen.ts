import { HostOperationError } from '../errors'
import type { AgentEventPayload, PermissionMode } from '../protocol'
import type { HarnessAdapter, HarnessParser } from './types'
import { asRecord, observeNativeSession, stringField, textFromContentBlocks } from './util'

const QWEN_MODES: PermissionMode[] = ['read_only', 'workspace_write', 'unattended']

function approvalModeFor(mode: PermissionMode): string {
  switch (mode) {
    case 'read_only':
      return 'plan'
    case 'workspace_write':
      return 'auto-edit'
    case 'unattended':
      return 'yolo'
    default:
      throw new HostOperationError(
        'UNSUPPORTED_PERMISSION_MODE',
        `Qwen Code does not support permission mode "${mode}"`
      )
  }
}

function qwenArgs(mode: PermissionMode, resumeSessionId: string | null): string[] {
  const args = [
    '--output-format',
    'stream-json',
    '--include-partial-messages',
    '--approval-mode',
    approvalModeFor(mode)
  ]
  if (resumeSessionId !== null) args.push('--resume', resumeSessionId)
  return args
}

function createQwenParser(): HarnessParser {
  let sawJson = false
  let nativeSessionId: string | null = null
  let assistantText = ''
  let finalText: string | null = null
  let error: string | null = null
  let emittedFinal = false
  let emittedError = false
  const plain: string[] = []

  const observe = (out: AgentEventPayload[], event: Record<string, unknown>): void => {
    nativeSessionId = observeNativeSession(nativeSessionId, out, event.session_id)
    nativeSessionId = observeNativeSession(nativeSessionId, out, event.sessionId)
  }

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
      observe(out, event)
      const type = stringField(event, 'type')
      if (type === 'assistant') {
        const message = asRecord(event.message)
        const content = message?.content
        if (Array.isArray(content)) {
          for (const block of content) {
            const record = asRecord(block)
            const blockType = stringField(record, 'type')
            if (blockType === 'tool_use') {
              const name = stringField(record, 'name')
              if (name) out.push({ kind: 'tool', name: name.slice(0, 200) })
            }
          }
        }
        const text = textFromContentBlocks(content)
        if (text) assistantText += text
        return out
      }
      if (type === 'stream_event') {
        const streamEvent = asRecord(event.event)
        const streamType = stringField(streamEvent, 'type')
        if (streamType === 'content_block_delta') {
          const delta = asRecord(streamEvent?.delta)
          if (stringField(delta, 'type') === 'text_delta') {
            const text = stringField(delta, 'text')
            if (text !== null) {
              assistantText += text
              out.push({ kind: 'text_delta', text })
            }
          }
        }
        return out
      }
      if (type === 'system' || type === 'user') {
        return out
      }
      if (type === 'error') {
        const message =
          stringField(event, 'message') ??
          stringField(asRecord(event.error), 'message') ??
          'Qwen Code reported an error.'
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
          stringField(event, 'response') ??
          (assistantText.trim().length > 0 ? assistantText : '')
        const isError = event.is_error === true || stringField(event, 'subtype') === 'error'
        if (isError) {
          error = resultText.trim().length > 0 ? resultText.trim() : 'Qwen Code reported an error.'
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
          error = 'Qwen Code returned no result event'
          events.push({ kind: 'error', detail: error })
        }
      }
      return { events, finalText, error, nativeSessionId }
    }
  }
}

export const qwenAdapter: HarnessAdapter = {
  id: 'qwen',
  label: 'Qwen Code',
  command: 'qwen',
  aliases: ['qwen-code'],
  versionArgs: ['--version'],
  tier: 'structured',
  capabilities: {
    promptInput: 'stdin',
    streaming: true,
    toolEvents: true,
    resume: 'explicit',
    permissionModes: QWEN_MODES,
    cancel: 'process-tree'
  },
  buildArgs: ({ mode, resumeSessionId }) => qwenArgs(mode, resumeSessionId),
  createParser: createQwenParser
}
