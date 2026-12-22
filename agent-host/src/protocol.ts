import { z } from 'zod'

/**
 * iCode Dive Agent Host protocol, v2.
 *
 * The detached Node host owns coding-agent processes and session truth.
 * Harness IDs are catalog strings with capabilities; session IDs are durable
 * conversation identities and incarnation IDs name one real process lifetime.
 * The Go sidecar owns workspace selection, policy, approvals and voice
 * binding, and speaks this protocol over a profile-scoped local socket.
 */

export const AGENT_HOST_PROTOCOL_VERSION = 2
export const MAX_FRAME_BYTES = 4 * 1024 * 1024
export const MAX_REQUEST_TIMEOUT_MS = 60_000
export const HELLO_TIMEOUT_MS = 3_000
export const MAX_PROMPT_LENGTH = 20_000

/**
 * Harness IDs are catalog-owned strings. The host validates each request
 * against the live catalog; new adapters must not require protocol changes.
 */
export type HarnessId = string
export const harnessIdSchema = z
  .string()
  .min(1)
  .max(64)
  .regex(/^[a-z0-9][a-z0-9._-]*$/u, 'must be a lowercase harness id')

export const PERMISSION_MODES = ['read_only', 'workspace_write', 'unattended'] as const
export type PermissionMode = (typeof PERMISSION_MODES)[number]
export const permissionModeSchema = z.enum(PERMISSION_MODES)

export const SUPPORT_TIERS = ['structured', 'basic'] as const
export type SupportTier = (typeof SUPPORT_TIERS)[number]
export const supportTierSchema = z.enum(SUPPORT_TIERS)

export const RESUME_MODES = ['explicit', 'create_token', 'continue_last', 'none'] as const
export type ResumeMode = (typeof RESUME_MODES)[number]
export const resumeModeSchema = z.enum(RESUME_MODES)

export const HOST_FAILURE_CODES = [
  'BAD_REQUEST',
  'AUTH_FAILED',
  'UNSUPPORTED_VERSION',
  'FRAME_TOO_LARGE',
  'SESSION_NOT_FOUND',
  'SESSION_LIVE',
  'STALE_INCARNATION',
  'HARNESS_NOT_FOUND',
  'HARNESS_UNAVAILABLE',
  'UNSUPPORTED_PERMISSION_MODE',
  'CWD_INVALID',
  'SPAWN_FAILED',
  'INTERNAL'
] as const
export type HostFailureCode = (typeof HOST_FAILURE_CODES)[number]

export const HOST_ERROR_CODES = z.enum(HOST_FAILURE_CODES)

export const hostErrorSchema = z.strictObject({
  code: HOST_ERROR_CODES,
  message: z.string().min(1).max(500),
  detail: z.string().max(4000).optional()
})
export type HostError = z.infer<typeof hostErrorSchema>

export const hostHelloRequestSchema = z.strictObject({
  type: z.literal('hello'),
  protocolVersion: z.number().int().min(1).max(1000),
  token: z.string().min(1).max(512),
  clientId: wireIdSchema()
})

export const hostHelloResponseSchema = z.strictObject({
  type: z.literal('hello'),
  ok: z.literal(true),
  protocolVersion: z.number().int().min(1).max(1000),
  hostPid: z.number().int().min(1),
  startedAt: timestampSchema(),
  hostVersion: z.string().min(1).max(64)
})

export const hostHelloFailureSchema = z.strictObject({
  type: z.literal('hello'),
  ok: z.literal(false),
  error: hostErrorSchema
})

function wireIdSchema(): z.ZodString {
  return z
    .string()
    .min(1)
    .max(128)
    .regex(/^[A-Za-z0-9._:-]+$/, 'must contain only [A-Za-z0-9._:-]')
}

function timestampSchema(): z.ZodNumber {
  return z.number().int().nonnegative()
}

export const wireSessionIdSchema = wireIdSchema()
export const wireIncarnationIdSchema = z
  .string()
  .min(8)
  .max(64)
  .regex(/^[A-Za-z0-9_-]+$/, 'must contain only [A-Za-z0-9_-]')

export function isAbsolutePathLike(value: string): boolean {
  if (value.length === 0 || value.includes('\u0000')) return false
  if (value.startsWith('/')) return true
  if (/^[A-Za-z]:[\\/]/u.test(value)) return true
  return value.startsWith('\\\\')
}

export const absolutePathSchema = z
  .string()
  .min(1)
  .max(4096)
  .refine(isAbsolutePathLike, 'must be an absolute path')

const envSchema = z
  .record(
    z
      .string()
      .min(1)
      .max(128)
      .regex(/^[A-Za-z_][A-Za-z0-9_]*$/, 'must be an environment variable name'),
    z.string().max(16384)
  )
  .refine((value) => Object.keys(value).length <= 32, 'at most 32 variables')

export const harnessCapabilitiesSchema = z.strictObject({
  promptInput: z.enum(['stdin', 'argv']),
  streaming: z.boolean(),
  toolEvents: z.boolean(),
  resume: resumeModeSchema,
  permissionModes: z.array(permissionModeSchema).min(1),
  cancel: z.enum(['process-tree', 'graceful'])
})
export type HarnessCapabilities = z.infer<typeof harnessCapabilitiesSchema>

export const harnessSummarySchema = z.strictObject({
  id: harnessIdSchema,
  label: z.string().min(1).max(100),
  command: z.string().min(1).max(200),
  resumable: z.boolean(),
  supportsUnattended: z.boolean(),
  tier: supportTierSchema,
  capabilities: harnessCapabilitiesSchema
})
export type HarnessSummary = z.infer<typeof harnessSummarySchema>

export const harnessDetectionSchema = z.strictObject({
  harness: harnessIdSchema,
  status: z.enum(['available', 'unavailable', 'needs_auth', 'detection_failed']),
  command: z.string().min(1).max(4096).optional(),
  version: z.string().min(1).max(200).optional(),
  reason: z.string().min(1).max(100).optional(),
  detail: z.string().max(4000).optional()
})
export type HarnessDetection = z.infer<typeof harnessDetectionSchema>

export const agentEventKindSchema = z.enum([
  'native_session',
  'text_delta',
  'text_final',
  'tool',
  'error'
])
export type AgentEventKind = z.infer<typeof agentEventKindSchema>

export const agentEventPayloadSchema = z
  .strictObject({
    kind: agentEventKindSchema,
    text: z.string().max(MAX_FRAME_BYTES).optional(),
    name: z.string().min(1).max(200).optional(),
    detail: z.string().max(4000).optional(),
    nativeSessionId: wireIdSchema().optional()
  })
  .superRefine((payload, context) => {
    if (payload.kind === 'native_session' && !payload.nativeSessionId) {
      context.addIssue({
        code: 'custom',
        path: ['nativeSessionId'],
        message: 'native_session events require nativeSessionId'
      })
    }
    if ((payload.kind === 'text_delta' || payload.kind === 'text_final') && payload.text === undefined) {
      context.addIssue({
        code: 'custom',
        path: ['text'],
        message: 'text events require text'
      })
    }
    if (payload.kind === 'tool' && !payload.name) {
      context.addIssue({
        code: 'custom',
        path: ['name'],
        message: 'tool events require name'
      })
    }
    if (payload.kind === 'error' && !payload.detail) {
      context.addIssue({
        code: 'custom',
        path: ['detail'],
        message: 'error events require detail'
      })
    }
  })
export type AgentEventPayload = z.infer<typeof agentEventPayloadSchema>

export const sessionStatusSchema = z.enum([
  'starting',
  'live',
  'completed',
  'failed',
  'cancelled'
])
export type AgentSessionStatus = z.infer<typeof sessionStatusSchema>

const sessionInfoShape = {
  sessionId: wireSessionIdSchema,
  incarnationId: wireIncarnationIdSchema,
  harness: harnessIdSchema,
  permissionMode: permissionModeSchema,
  cwd: absolutePathSchema,
  pid: z.number().int().min(-1),
  status: sessionStatusSchema,
  exitCode: z.number().int().nullable(),
  nativeSessionId: z.string().min(1).max(128).nullable(),
  stopRequested: z.boolean(),
  createdAt: timestampSchema(),
  startedAt: timestampSchema().nullable(),
  finishedAt: timestampSchema().nullable(),
  error: z.string().max(4000).nullable()
} as const

export const sessionInfoSchema = z
  .strictObject(sessionInfoShape)
  .refine((session) => session.sessionId !== session.incarnationId, {
    message: 'sessionId and incarnationId must be distinct'
  })
export type SessionInfo = z.infer<typeof sessionInfoSchema>

export const agentEventRecordSchema = z.strictObject({
  seq: z.number().int().nonnegative(),
  payload: agentEventPayloadSchema
})
export type AgentEventRecord = z.infer<typeof agentEventRecordSchema>

export const sessionSnapshotSchema = z.strictObject({
  nextSeq: z.number().int().nonnegative(),
  events: z.array(agentEventRecordSchema).max(20_000),
  truncated: z.boolean()
})
export type SessionSnapshot = z.infer<typeof sessionSnapshotSchema>

export const createOrAttachPayloadSchema = z
  .strictObject({
    ...sessionInfoShape,
    created: z.boolean(),
    snapshot: sessionSnapshotSchema
  })
  .refine((session) => session.sessionId !== session.incarnationId, {
    message: 'sessionId and incarnationId must be distinct'
  })
export type CreateOrAttachPayload = z.infer<typeof createOrAttachPayloadSchema>

export const sessionSnapshotPayloadSchema = z
  .strictObject({
    ...sessionInfoShape,
    snapshot: sessionSnapshotSchema
  })
  .refine((session) => session.sessionId !== session.incarnationId, {
    message: 'sessionId and incarnationId must be distinct'
  })
export type SessionSnapshotPayload = z.infer<typeof sessionSnapshotPayloadSchema>

export const listSessionsPayloadSchema = z.strictObject({
  hostPid: z.number().int().min(1),
  startedAt: timestampSchema(),
  sessions: z.array(sessionInfoSchema).max(1024),
  liveSessions: z.number().int().nonnegative(),
  connectedClients: z.number().int().nonnegative()
})
export type ListSessionsPayload = z.infer<typeof listSessionsPayloadSchema>

export const shutdownIfIdlePayloadSchema = z.strictObject({
  shutdown: z.boolean(),
  reason: z.enum(['idle', 'live_sessions', 'connected_clients']).optional(),
  liveSessions: z.number().int().nonnegative(),
  connectedClients: z.number().int().nonnegative()
})
export type ShutdownIfIdlePayload = z.infer<typeof shutdownIfIdlePayloadSchema>

export const listHarnessesPayloadSchema = z.strictObject({
  harnesses: z.array(harnessSummarySchema).max(64)
})
export type ListHarnessesPayload = z.infer<typeof listHarnessesPayloadSchema>

export const detectHarnessesPayloadSchema = z.strictObject({
  results: z.array(harnessDetectionSchema).max(64)
})
export type DetectHarnessesPayload = z.infer<typeof detectHarnessesPayloadSchema>

const requestBase = {
  type: z.literal('request'),
  id: wireIdSchema()
} as const

export const createOrAttachParamsSchema = z
  .strictObject({
    sessionId: wireSessionIdSchema,
    harness: harnessIdSchema,
    cwd: absolutePathSchema,
    prompt: z.string().max(MAX_PROMPT_LENGTH).optional(),
    resumeSessionId: z
      .string()
      .min(1)
      .max(128)
      .regex(/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/, 'must be a safe native session id')
      .optional(),
    permissionMode: permissionModeSchema.optional(),
    env: envSchema.optional(),
    attachOnly: z.boolean().optional()
  })
  .superRefine((params, context) => {
    if (params.attachOnly !== true && (params.prompt === undefined || params.prompt.trim().length === 0)) {
      context.addIssue({
        code: 'custom',
        path: ['prompt'],
        message: 'prompt is required unless attachOnly is true'
      })
    }
  })
export type CreateOrAttachParams = z.infer<typeof createOrAttachParamsSchema>

export const createOrAttachRequestSchema = z.strictObject({
  ...requestBase,
  method: z.literal('createOrAttach'),
  params: createOrAttachParamsSchema
})

export const killRequestSchema = z.strictObject({
  ...requestBase,
  method: z.literal('kill'),
  params: z.strictObject({
    sessionId: wireSessionIdSchema,
    incarnationId: wireIncarnationIdSchema
  })
})

export const listSessionsRequestSchema = z.strictObject({
  ...requestBase,
  method: z.literal('listSessions'),
  params: z.strictObject({})
})

export const sessionSnapshotRequestSchema = z.strictObject({
  ...requestBase,
  method: z.literal('sessionSnapshot'),
  params: z.strictObject({
    sessionId: wireSessionIdSchema
  })
})

export const listHarnessesRequestSchema = z.strictObject({
  ...requestBase,
  method: z.literal('listHarnesses'),
  params: z.strictObject({})
})

export const detectHarnessesRequestSchema = z.strictObject({
  ...requestBase,
  method: z.literal('detectHarnesses'),
  params: z.strictObject({
    harness: harnessIdSchema.optional()
  })
})

export const shutdownIfIdleRequestSchema = z.strictObject({
  ...requestBase,
  method: z.literal('shutdownIfIdle'),
  params: z.strictObject({})
})

export const shutdownRequestSchema = z.strictObject({
  ...requestBase,
  method: z.literal('shutdown'),
  params: z.strictObject({})
})

export const pingRequestSchema = z.strictObject({
  ...requestBase,
  method: z.literal('ping'),
  params: z.strictObject({})
})

export const hostRequestSchema = z.discriminatedUnion('method', [
  createOrAttachRequestSchema,
  killRequestSchema,
  listSessionsRequestSchema,
  sessionSnapshotRequestSchema,
  listHarnessesRequestSchema,
  detectHarnessesRequestSchema,
  shutdownIfIdleRequestSchema,
  shutdownRequestSchema,
  pingRequestSchema
])
export type HostRequest = z.infer<typeof hostRequestSchema>

export const hostSuccessResponseSchema = z.strictObject({
  type: z.literal('response'),
  id: wireIdSchema(),
  ok: z.literal(true),
  payload: z.unknown()
})

export const hostErrorResponseSchema = z.strictObject({
  type: z.literal('response'),
  id: wireIdSchema(),
  ok: z.literal(false),
  error: hostErrorSchema
})

export const hostResponseSchema = z.union([
  hostSuccessResponseSchema,
  hostErrorResponseSchema
])
export type HostResponse = z.infer<typeof hostResponseSchema>

export const hostSpawnedEventSchema = z
  .strictObject({
    type: z.literal('event'),
    event: z.literal('spawned'),
    sessionId: wireSessionIdSchema,
    incarnationId: wireIncarnationIdSchema,
    pid: z.number().int().min(1)
  })
  .refine((event) => event.sessionId !== event.incarnationId, {
    message: 'sessionId and incarnationId must be distinct'
  })

export const hostAgentEventSchema = z
  .strictObject({
    type: z.literal('event'),
    event: z.literal('agent-event'),
    sessionId: wireSessionIdSchema,
    incarnationId: wireIncarnationIdSchema,
    seq: z.number().int().nonnegative(),
    payload: agentEventPayloadSchema
  })
  .refine((event) => event.sessionId !== event.incarnationId, {
    message: 'sessionId and incarnationId must be distinct'
  })

export const hostExitEventSchema = z
  .strictObject({
    type: z.literal('event'),
    event: z.literal('exit'),
    sessionId: wireSessionIdSchema,
    incarnationId: wireIncarnationIdSchema,
    exitCode: z.number().int().nullable(),
    signal: z.number().int().nullable().optional(),
    requested: z.boolean().optional(),
    status: z.enum(['completed', 'failed', 'cancelled'])
  })
  .refine((event) => event.sessionId !== event.incarnationId, {
    message: 'sessionId and incarnationId must be distinct'
  })

export const hostLaggedEventSchema = z
  .strictObject({
    type: z.literal('event'),
    event: z.literal('lagged'),
    sessionId: wireSessionIdSchema,
    incarnationId: wireIncarnationIdSchema,
    fromSeq: z.number().int().nonnegative(),
    toSeq: z.number().int().nonnegative(),
    message: z.string().max(300)
  })
  .refine((event) => event.sessionId !== event.incarnationId, {
    message: 'sessionId and incarnationId must be distinct'
  })

export const hostEventSchema = z.discriminatedUnion('event', [
  hostSpawnedEventSchema,
  hostAgentEventSchema,
  hostExitEventSchema,
  hostLaggedEventSchema
])
export type HostEvent = z.infer<typeof hostEventSchema>

export type HostHelloRequest = z.infer<typeof hostHelloRequestSchema>
export type HostHelloResponse = z.infer<typeof hostHelloResponseSchema>
export type HostHelloFailure = z.infer<typeof hostHelloFailureSchema>
export type HostClientMessage = HostHelloRequest | HostRequest
export type HostServerMessage =
  | HostHelloResponse
  | HostHelloFailure
  | HostResponse
  | HostEvent

export function checkHelloProtocolVersion(
  hello: Pick<HostHelloRequest, 'protocolVersion'>
): HostError | null {
  if (hello.protocolVersion === AGENT_HOST_PROTOCOL_VERSION) return null
  return {
    code: 'UNSUPPORTED_VERSION',
    message: `Agent Host protocol is v${String(AGENT_HOST_PROTOCOL_VERSION)}, client sent v${String(hello.protocolVersion)}`
  }
}

export function isHostEventFor(
  event: HostEvent,
  expected: { sessionId: string; incarnationId: string | null }
): boolean {
  if (event.sessionId !== expected.sessionId) return false
  return expected.incarnationId === null ? true : event.incarnationId === expected.incarnationId
}
