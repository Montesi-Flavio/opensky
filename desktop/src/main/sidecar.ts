import { ChildProcessWithoutNullStreams, spawn } from 'node:child_process';
import { EventEmitter } from 'node:events';
import fs from 'node:fs';
import path from 'node:path';
import type { LiveEvent, SidecarStatus } from '../shared/rpc';

interface PendingRequest {
  resolve: (value: unknown) => void;
  reject: (error: Error) => void;
}

export interface SidecarRpcErrorInfo {
  rpcCode?: number;
  appCode?: string;
  message: string;
  detail?: string;
}

export class SidecarClient extends EventEmitter {
  private child: ChildProcessWithoutNullStreams | null = null;
  private nextId = 1;
  private readonly pending = new Map<number, PendingRequest>();
  private stdoutBuffer = '';
  private stopping = false;
  private logStream: fs.WriteStream | null = null;
  private errorFactory: ((info: SidecarRpcErrorInfo) => Error) | null = null;

  constructor(
    private readonly binaryPath: string,
    private readonly args: string[],
    private readonly logPath: string,
    private readonly env: NodeJS.ProcessEnv = process.env,
  ) {
    super();
  }

  setErrorFactory(factory: (info: SidecarRpcErrorInfo) => Error): void {
    this.errorFactory = factory;
  }

  start(): void {
    if (this.child) {
      return;
    }
    fs.mkdirSync(path.dirname(this.logPath), { recursive: true });
    this.logStream = fs.createWriteStream(this.logPath, { flags: 'a' });
    this.stopping = false;
    this.stdoutBuffer = '';

    try {
      this.child = spawn(this.binaryPath, this.args, {
        stdio: ['pipe', 'pipe', 'pipe'],
        windowsHide: true,
        env: this.env,
      });
    } catch (error) {
      this.emitStatus({
        alive: false,
        message: `failed to start sidecar: ${error instanceof Error ? error.message : String(error)}`,
      });
      return;
    }

    const child = this.child;
    child.stdout.setEncoding('utf8');
    child.stdout.on('data', (chunk: string) => this.onStdoutChunk(chunk));
    child.stderr.on('data', (chunk: Buffer | string) => {
      this.logStream?.write(chunk);
    });
    // Writing to a sidecar that has just died fails with EPIPE. Without a
    // listener that stream error is thrown in the main process; the write
    // callback and the 'exit' handler already reject the pending requests.
    child.stdin.on('error', (error) => {
      this.logStream?.write(`[stdin error] ${error.message}\n`);
    });
    child.on('error', (error) => {
      this.rejectPending(new Error(`sidecar error: ${error.message}`));
      this.emitStatus({ alive: false, message: `sidecar error: ${error.message}` });
    });
    child.on('exit', (code, signal) => {
      this.child = null;
      this.rejectPending(new Error(`sidecar exited (code=${code ?? 'null'}, signal=${signal ?? 'null'})`));
      if (!this.stopping) {
        this.emitStatus({
          alive: false,
          message: `sidecar exited (code=${code ?? 'null'}, signal=${signal ?? 'null'})`,
        });
      }
      this.logStream?.end();
      this.logStream = null;
    });

    this.emitStatus({ alive: true, pid: child.pid });
  }

  request<T>(method: string, params?: unknown): Promise<T> {
    return new Promise<T>((resolve, reject) => {
      if (!this.child || !this.child.stdin.writable) {
        reject(new Error('sidecar is not running'));
        return;
      }
      const id = this.nextId++;
      this.pending.set(id, { resolve: resolve as (value: unknown) => void, reject });
      const line = `${JSON.stringify({ jsonrpc: '2.0', id, method, params })}\n`;
      this.child.stdin.write(line, (error) => {
        if (error) {
          this.pending.delete(id);
          reject(error);
        }
      });
    });
  }

  notify(method: string, params?: unknown): void {
    if (!this.child || !this.child.stdin.writable) {
      throw new Error('sidecar is not running');
    }
    const line = `${JSON.stringify({ jsonrpc: '2.0', method, params })}\n`;
    this.child.stdin.write(line, (error) => {
      if (error) {
        this.logStream?.write(`[notify error] ${error.message}\n`);
      }
    });
  }

  async shutdown(timeoutMs = 2000): Promise<void> {
    const child = this.child;
    if (!child) {
      return;
    }
    this.stopping = true;
    try {
      child.stdin.end();
    } catch {
      // ignore
    }
    await new Promise<void>((resolve) => {
      if (child.exitCode !== null || child.killed) {
        resolve();
        return;
      }
      const timer = setTimeout(() => {
        try {
          child.kill();
        } catch {
          // ignore
        }
        resolve();
      }, timeoutMs);
      child.once('exit', () => {
        clearTimeout(timer);
        resolve();
      });
    });
    this.child = null;
    this.logStream?.end();
    this.logStream = null;
  }

  private onStdoutChunk(chunk: string): void {
    this.stdoutBuffer += chunk;
    let newline = this.stdoutBuffer.indexOf('\n');
    while (newline >= 0) {
      const line = this.stdoutBuffer.slice(0, newline).trim();
      this.stdoutBuffer = this.stdoutBuffer.slice(newline + 1);
      if (line) {
        this.handleLine(line);
      }
      newline = this.stdoutBuffer.indexOf('\n');
    }
  }

  private handleLine(line: string): void {
    let message: {
      id?: number | string | null;
      method?: string;
      params?: unknown;
      result?: unknown;
      error?: {
        code?: number;
        message?: string;
        data?: { code?: string; detail?: string } | null;
      };
    };
    try {
      message = JSON.parse(line);
    } catch {
      this.logStream?.write(`[invalid stdout line] ${line}\n`);
      return;
    }

    if (message.method === 'live.event' && message.params) {
      this.emit('live', message.params as LiveEvent);
      return;
    }

    if (message.id !== undefined && message.id !== null) {
      const id = Number(message.id);
      const pending = this.pending.get(id);
      if (!pending) {
        return;
      }
      this.pending.delete(id);
      if (message.error) {
        const error = message.error;
        const info: SidecarRpcErrorInfo = {
          rpcCode: typeof error.code === 'number' ? error.code : undefined,
          appCode:
            error.data && typeof error.data === 'object' && typeof error.data.code === 'string'
              ? error.data.code
              : undefined,
          message: error.message ?? 'sidecar RPC error',
          detail:
            error.data &&
            typeof error.data === 'object' &&
            typeof error.data.detail === 'string'
              ? error.data.detail
              : undefined,
        };
        pending.reject(this.errorFactory ? this.errorFactory(info) : new Error(info.message));
      } else {
        pending.resolve(message.result);
      }
    }
  }

  private rejectPending(error: Error): void {
    for (const pending of this.pending.values()) {
      pending.reject(error);
    }
    this.pending.clear();
  }

  private emitStatus(status: SidecarStatus): void {
    this.emit('status', status);
  }
}
