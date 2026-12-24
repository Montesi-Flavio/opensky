import fs from 'node:fs';
import path from 'node:path';
import { safeStorage } from 'electron';

interface StoredEntry {
  encrypted: string;
  updatedAt: string;
}

interface StoredSecrets {
  version: 1;
  liveApiKey?: StoredEntry;
  plannerApiKey?: StoredEntry;
}

type SecretKind = 'liveApiKey' | 'plannerApiKey';

/**
 * Stores provider API keys encrypted with Electron safeStorage (DPAPI on
 * Windows, Keychain on macOS, OS keyring/libsecret on Linux). Plaintext keys
 * are never written to disk, returned to the renderer, or logged.
 */
export class SecretStore {
  constructor(private readonly filePath: string) {}

  hasLiveApiKey(): boolean {
    return this.entry('liveApiKey') !== null;
  }

  getLiveApiKey(): string | null {
    return this.decryptEntry(this.entry('liveApiKey'));
  }

  setLiveApiKey(key: string): void {
    this.setSecret('liveApiKey', key);
  }

  clearLiveApiKey(): void {
    this.clearSecret('liveApiKey');
  }

  hasPlannerApiKey(): boolean {
    return this.entry('plannerApiKey') !== null;
  }

  getPlannerApiKey(): string | null {
    return this.decryptEntry(this.entry('plannerApiKey'));
  }

  setPlannerApiKey(key: string): void {
    this.setSecret('plannerApiKey', key);
  }

  clearPlannerApiKey(): void {
    this.clearSecret('plannerApiKey');
  }

  private setSecret(kind: SecretKind, key: string): void {
    const trimmed = key.trim();
    if (!trimmed) {
      throw new Error('API key must not be empty');
    }
    if (trimmed.length > 8192) {
      throw new Error('API key is too long');
    }
    if (!safeStorage.isEncryptionAvailable()) {
      throw new Error('OS secure storage is not available on this system');
    }
    const encrypted = safeStorage.encryptString(trimmed).toString('base64');
    const current = this.read();
    current[kind] = { encrypted, updatedAt: new Date().toISOString() };
    this.write(current);
  }

  private clearSecret(kind: SecretKind): void {
    const current = this.read();
    delete current[kind];
    this.write(current);
  }

  private entry(kind: SecretKind): StoredEntry | null {
    return this.read()[kind] ?? null;
  }

  private decryptEntry(entry: StoredEntry | null): string | null {
    if (!entry || !safeStorage.isEncryptionAvailable()) {
      return null;
    }
    try {
      const value = safeStorage.decryptString(Buffer.from(entry.encrypted, 'base64')).trim();
      return value || null;
    } catch {
      return null;
    }
  }

  private read(): StoredSecrets {
    try {
      const raw = JSON.parse(fs.readFileSync(this.filePath, 'utf8')) as unknown;
      if (!raw || typeof raw !== 'object') {
        return { version: 1 };
      }
      const record = raw as Record<string, unknown>;
      const liveApiKey = this.parseEntry(record.liveApiKey);
      const plannerApiKey = this.parseEntry(record.plannerApiKey);
      const out: StoredSecrets = { version: 1 };
      if (liveApiKey) out.liveApiKey = liveApiKey;
      if (plannerApiKey) out.plannerApiKey = plannerApiKey;
      return out;
    } catch {
      return { version: 1 };
    }
  }

  private parseEntry(value: unknown): StoredEntry | null {
    if (!value || typeof value !== 'object') {
      return null;
    }
    const entry = value as Record<string, unknown>;
    if (typeof entry.encrypted !== 'string' || !entry.encrypted) {
      return null;
    }
    return {
      encrypted: entry.encrypted,
      updatedAt: typeof entry.updatedAt === 'string' ? entry.updatedAt : '',
    };
  }

  private write(data: StoredSecrets): void {
    fs.mkdirSync(path.dirname(this.filePath), { recursive: true });
    const temp = `${this.filePath}.tmp`;
    fs.writeFileSync(temp, `${JSON.stringify(data, null, 2)}\n`, { encoding: 'utf8', mode: 0o600 });
    try {
      fs.chmodSync(temp, 0o600);
    } catch {
      // Best-effort on platforms without POSIX permissions.
    }
    fs.renameSync(temp, this.filePath);
  }
}
