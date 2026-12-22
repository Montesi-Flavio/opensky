import { appendFileSync, mkdirSync } from 'node:fs'
import { join } from 'node:path'
import {
  AGENT_HOST_DIR_ENV,
  agentHostPathsFromEnv
} from './paths'
import { createAgentHost } from './server'

try {
  if (!process.env[AGENT_HOST_DIR_ENV]) {
    throw new Error(`${AGENT_HOST_DIR_ENV} is required`)
  }
  const paths = agentHostPathsFromEnv(process.env)
  createAgentHost({ paths })
} catch (error) {
  const message = error instanceof Error ? `${error.stack ?? error.message}` : String(error)
  const dir = process.env[AGENT_HOST_DIR_ENV]
  try {
    if (dir) {
      mkdirSync(dir, { recursive: true, mode: 0o700 })
      appendFileSync(join(dir, 'host.log'), `${new Date().toISOString()} ${message}\n`)
    }
  } catch {
    // no log directory available
  }
  process.stderr.write(`[icode-dive-agent-host] ${message}\n`)
  process.exit(1)
}
