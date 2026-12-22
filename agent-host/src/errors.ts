import type { HostError, HostFailureCode } from './protocol'

export class HostOperationError extends Error {
  constructor(
    readonly code: HostFailureCode,
    message: string,
    readonly detail?: string
  ) {
    super(message)
    this.name = 'HostOperationError'
  }
}

export function toHostError(error: unknown): HostError {
  if (error instanceof HostOperationError) {
    return {
      code: error.code,
      message: error.message,
      ...(error.detail ? { detail: error.detail } : {})
    }
  }
  return {
    code: 'INTERNAL',
    message: error instanceof Error ? error.message : 'Agent Host request failed'
  }
}

export function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
