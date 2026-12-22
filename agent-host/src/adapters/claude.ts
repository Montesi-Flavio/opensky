import { HostOperationError } from '../errors'
import type { AgentEventPayload, PermissionMode } from '../protocol'
import type { HarnessAdapter, HarnessParser } from './types'
import { asRecord, observeNativeSession, stringField } from './util'

function claudeArgs(mode: PermissionMode, resumeSessionId: string | null): string[] {
  if (!CLAUDE_MODES.includes(mode)) {
    throw new HostOperationError(
      'UNSUPPORTED_PERMISSION_MODE',
      `Claude Code does not support permission mode "${mode}"`
    )
  }
  const args = ['-p']
  if (resumeSessionId !== null) args.push('--resume', resumeSessionId)
  args.push('--output-format', 'stream-json', '--verbose', '--include-partial-messages')
  if (mode === 'unattended') {
    args.push('--dangerously-skip-permissions')
  } else if (mode === 'read_only') {
    args.push('--permission-mode', 'plan')
  } else {
    args.push('--permission-mode', 'acceptEdits')
  }
  return args
}

const CLAUDE_MODES: PermissionMode[] = ['read_only', 'workspace_write', 'unattended']

function createClaudeParser(): HarnessParser {
  let sawJson = false
  let finalText: string | null = null
  let error: string | null = null
  let nativeSessionId: string | null = null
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
      const type = stringField(event, 'type')
      if (type === 'stream_event') {
        const streamEvent = asRecord(event.event)
        const streamType = stringField(streamEvent, 'type')
        if (streamType === 'content_block_delta') {
          const delta = asRecord(streamEvent?.delta)
          if (stringField(delta, 'type') === 'text_delta') {
            const text = stringField(delta, 'text')
            if (text !== null) out.push({ kind: 'text_delta', text })
          }
        } else if (streamType === 'content_block_start') {
          const block = asRecord(streamEvent?.content_block)
          const name = stringField(block, 'name')
          if (stringField(block, 'type') === 'tool_use' && name !== null) {
            out.push({ kind: 'tool', name: name.slice(0, 200) })
          }
        }
        return out
      }
      if (type !== 'result') return out
      const resultText = stringField(event, 'result') ?? ''
      if (event.is_error === true) {
        error = resultText.trim().length > 0 ? resultText.trim() : 'Claude Code reported an error.'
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
    },
    finish() {
      const events: AgentEventPayload[] = []
      if (error !== null) {
        if (!emittedError) events.push({ kind: 'error', detail: error.slice(0, 4_000) })
        return { events, finalText, error, nativeSessionId }
      }
      if (finalText === null) {
        if (!sawJson && plain.length > 0) {
          finalText = plain.join('\n')
          if (!emittedFinal) events.push({ kind: 'text_final', text: finalText })
        } else if (sawJson) {
          error = 'Claude Code returned no result event'
          events.push({ kind: 'error', detail: error })
        }
      }
      return { events, finalText, error, nativeSessionId }
    }
  }
}

export const claudeAdapter: HarnessAdapter = {
  id: 'claude',
  label: 'Claude Code',
  command: 'claude',
  aliases: ['claude-code'],
  versionArgs: ['--version'],
  tier: 'structured',
  capabilities: {
    promptInput: 'stdin',
    streaming: true,
    toolEvents: true,
    resume: 'explicit',
    permissionModes: CLAUDE_MODES,
    cancel: 'process-tree'
  },
  buildArgs: ({ mode, resumeSessionId }) => claudeArgs(mode, resumeSessionId),
  createParser: createClaudeParser
}
