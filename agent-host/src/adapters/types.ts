import type {
  AgentEventPayload,
  HarnessCapabilities,
  HarnessId,
  HarnessSummary,
  PermissionMode,
  SupportTier
} from '../protocol'

export type HarnessCommandOverride = {
  command: string
  /** Test seam: args placed before the harness's own argv (for example a script path after node). */
  prefixArgs?: string[]
}

export type HarnessContext = {
  env: NodeJS.ProcessEnv
  overrides?: Partial<Record<HarnessId, HarnessCommandOverride>>
}

export type HarnessParserResult = {
  events: AgentEventPayload[]
  finalText: string | null
  error: string | null
  nativeSessionId: string | null
}

export type HarnessParser = {
  pushLine(line: string): AgentEventPayload[]
  finish(): HarnessParserResult
}

export type HarnessBuildInput = {
  mode: PermissionMode
  resumeSessionId: string | null
  createToken?: string
  /** Present only for adapters whose CLI takes the prompt as an argv value. */
  prompt?: string
}

export type HarnessAdapter = {
  id: HarnessId
  label: string
  /** Canonical executable name. */
  command: string
  /** Additional executable names tried after command. */
  aliases: string[]
  versionArgs: string[]
  tier: SupportTier
  capabilities: HarnessCapabilities
  buildArgs(input: HarnessBuildInput): string[]
  createParser(): HarnessParser
}

export function summaryOf(adapter: HarnessAdapter): HarnessSummary {
  return {
    id: adapter.id,
    label: adapter.label,
    command: adapter.command,
    resumable: adapter.capabilities.resume !== 'none',
    supportsUnattended: adapter.capabilities.permissionModes.includes('unattended'),
    tier: adapter.tier,
    capabilities: adapter.capabilities
  }
}
