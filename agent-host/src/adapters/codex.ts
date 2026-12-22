import { HostOperationError } from '../errors'
import type { AgentEventPayload, PermissionMode } from '../protocol'
import type { HarnessAdapter, HarnessParser } from './types'
import { asRecord, observeNativeSession, stringField } from './util'

const CODEX_MODES: PermissionMode[] = ['read_only', 'workspace_write', 'unattended']

function sandboxFor(mode: PermissionMode): string {
  if (!CODEX_MODES.includes(mode)) {
    throw new HostOperationError(
      'UNSUPPORTED_PERMISSION_MODE',
      `Codex does not support permission mode "${mode}"`
    )
  }
  return mode === 'read_only' ? 'read-only' : 'workspace-write'
}

function codexArgs(mode: PermissionMode, resumeSessionId: string | null): string[] {
  const sandbox = sandboxFor(mode)
  if (resumeSessionId !== null) {
    const args = ['-c', `sandbox_mode="${sandbox}"`]
    if (mode === 'unattended') args.push('-c', 'approval_policy="never"')
    args.push('exec', 'resume', resumeSessionId, '--json', '--skip-git-repo-check')
    return args
  }
  const args = ['exec', '--json', '--skip-git-repo-check', '-s', sandbox]
  if (mode === 'unattended') args.push('--approve-for-me')
  return args
}

function createCodexParser(): HarnessParser {
  let sawEvent = false
  let finalText: string | null = null
  let error: string | null = null
  let nativeSessionId: string | null = null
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
        return []
      }
      const event = asRecord(value)
      if (!event) return []
      sawEvent = true
      const out: AgentEventPayload[] = []
      const type = stringField(event, 'type')
      if (type === 'thread.started') {
        nativeSessionId = observeNativeSession(nativeSessionId, out, event.thread_id)
        return out
      }
      if (type === 'item.completed') {
        const item = asRecord(event.item)
        const itemType = stringField(item, 'type')
        if (itemType === 'agent_message') {
          const text = stringField(item, 'text')
          if (text !== null && text.trim().length > 0) {
            finalText = text.trim()
            out.push({ kind: 'text_final', text: finalText })
          }
        } else if (itemType !== null) {
          out.push({ kind: 'tool', name: itemType.slice(0, 200) })
        }
        return out
      }
      if (type === 'turn.failed') {
        const failure = asRecord(event.error)
        error =
          stringField(failure, 'message') ??
          stringField(event, 'message') ??
          'Codex reported a failed turn.'
        if (!emittedError) {
          emittedError = true
          out.push({ kind: 'error', detail: error.slice(0, 4_000) })
        }
        return out
      }
      if (type === 'error') {
        const message = stringField(event, 'message')
        if (message !== null && message.trim().length > 0) {
          error = message.trim()
          if (!emittedError) {
            emittedError = true
            out.push({ kind: 'error', detail: error.slice(0, 4_000) })
          }
        }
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
        if (sawEvent) {
          error = 'Codex returned no agent message'
          events.push({ kind: 'error', detail: error })
        } else if (plain.length > 0) {
          finalText = plain.join('\n')
          events.push({ kind: 'text_final', text: finalText })
        }
      }
      return { events, finalText, error, nativeSessionId }
    }
  }
}

export const codexAdapter: HarnessAdapter = {
  id: 'codex',
  label: 'Codex',
  command: 'codex',
  aliases: [],
  versionArgs: ['--version'],
  tier: 'structured',
  capabilities: {
    promptInput: 'stdin',
    streaming: false,
    toolEvents: true,
    resume: 'explicit',
    permissionModes: CODEX_MODES,
    cancel: 'process-tree'
  },
  buildArgs: ({ mode, resumeSessionId }) => codexArgs(mode, resumeSessionId),
  createParser: createCodexParser
}
