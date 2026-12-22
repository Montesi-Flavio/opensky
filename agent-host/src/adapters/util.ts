import type { AgentEventPayload } from '../protocol'

const NATIVE_SESSION_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/u

export function safeNativeSessionId(value: unknown): string | null {
  if (typeof value !== 'string') return null
  return NATIVE_SESSION_PATTERN.test(value) ? value : null
}

export function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === 'object' && value !== null ? (value as Record<string, unknown>) : null
}

export function stringField(record: Record<string, unknown> | null, key: string): string | null {
  const value = record?.[key]
  return typeof value === 'string' ? value : null
}

export function textFromContentBlocks(value: unknown): string | null {
  if (typeof value === 'string') return value
  if (!Array.isArray(value)) return null
  const parts: string[] = []
  for (const block of value) {
    const record = asRecord(block)
    if (!record) continue
    if (stringField(record, 'type') !== 'text') continue
    const text = stringField(record, 'text')
    if (text !== null) parts.push(text)
  }
  return parts.length > 0 ? parts.join('') : null
}

export function numberField(record: Record<string, unknown> | null, key: string): number | null {
  const value = record?.[key]
  return typeof value === 'number' && Number.isFinite(value) ? value : null
}

export function observeNativeSession(
  current: string | null,
  out: AgentEventPayload[],
  value: unknown
): string | null {
  const id = safeNativeSessionId(value)
  if (id === null || id === current) return current
  out.push({ kind: 'native_session', nativeSessionId: id })
  return id
}
