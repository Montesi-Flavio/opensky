import fs from 'node:fs';
import path from 'node:path';
import { safeStorage } from 'electron';

interface StoredEntry {
  encrypted: string;
  updatedAt: string;
}

interface StoredSecrets {
  version: 1;
  providerApiKey?: StoredEntry;
  liveApiKey?: StoredEntry;
}

type SecretName = 'providerApiKey' | 'liveApiKey';

/**
 * Stores provider and live API keys encrypted with Electron safeStorage
 * (DPAPI on Windows, Keychain on macOS, OS keyring/libsecret on Linux). The
 * plaintext key is never written to disk, returned to the renderer, or logged.
 */
export class SecretStore {
  constructor(private readonly filePath: string) {}

  hasApiKey(): boolean {
    return this.entry('providerApiKey') !== null;
  }

  getApiKey(): string | null {
    return this.decryptEntry(this.entry('providerApiKey'));
  }

  setApiKey(key: string): void {
    this.setEntry('providerApiKey', key);
  }

  clearApiKey(): void {
    this.setEntry('providerApiKey', null);
  }

  hasLiveApiKey(): boolean {
    return this.entry('liveApiKey') !== null;
  }

  getLiveApiKey(): string | null {
    return this.decryptEntry(this.entry('liveApiKey'));
  }

  setLiveApiKey(key: string): void {
    this.setEntry('liveApiKey', key);
  }

  clearLiveApiKey(): void {
    this.setEntry('liveApiKey', null);
  }

  private entry(name: SecretName): StoredEntry | null {
    const stored = this.read();
    return stored[name] ?? null;
  }

  private decryptEntry(entry: StoredEntry | null): string | null {
    if (!entry) {
      return null;
    }
    if (!safeStorage.isEncryptionAvailable()) {
      return null;
    }
    try {
      const value = safeStorage.decryptString(Buffer.from(entry.encrypted, 'base64')).trim();
      return value || null;
    } catch {
      return null;
    }
  }

  private setEntry(name: SecretName, key: string | null): void {
    const stored = this.read();
    const next: StoredSecrets = { version: 1 };
    if (stored.providerApiKey) {
      next.providerApiKey = stored.providerApiKey;
    }
    if (stored.liveApiKey) {
      next.liveApiKey = stored.liveApiKey;
    }
    if (key === null) {
      delete next[name];
      this.write(next);
      return;
    }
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
    next[name] = { encrypted, updatedAt: new Date().toISOString() };
    this.write(next);
  }

  private read(): StoredSecrets {
    try {
      const raw = JSON.parse(fs.readFileSync(this.filePath, 'utf8')) as unknown;
      if (!raw || typeof raw !== 'object') {
        return { version: 1 };
      }
      const record = raw as Record<string, unknown>;
      const result: StoredSecrets = { version: 1 };
      for (const name of ['providerApiKey', 'liveApiKey'] as SecretName[]) {
        const entry = record[name];
        if (!entry || typeof entry !== 'object') {
          continue;
        }
        const value = entry as Record<string, unknown>;
        if (typeof value.encrypted !== 'string' || !value.encrypted) {
          continue;
        }
        result[name] = {
          encrypted: value.encrypted,
          updatedAt: typeof value.updatedAt === 'string' ? value.updatedAt : '',
        };
      }
      return result;
    } catch {
      return { version: 1 };
    }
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
