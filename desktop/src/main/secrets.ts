import fs from 'node:fs';
import path from 'node:path';
import { safeStorage } from 'electron';

interface StoredSecrets {
  version: 1;
  providerApiKey?: {
    encrypted: string;
    updatedAt: string;
  };
}

/**
 * Stores the provider API key encrypted with Electron safeStorage (DPAPI on
 * Windows, Keychain on macOS, OS keyring/libsecret on Linux). The plaintext
 * key is never written to disk, returned to the renderer, or logged.
 */
export class SecretStore {
  constructor(private readonly filePath: string) {}

  hasApiKey(): boolean {
    const stored = this.read();
    return Boolean(stored?.providerApiKey?.encrypted);
  }

  getApiKey(): string | null {
    const stored = this.read();
    const encrypted = stored?.providerApiKey?.encrypted;
    if (!encrypted) {
      return null;
    }
    if (!safeStorage.isEncryptionAvailable()) {
      return null;
    }
    try {
      const value = safeStorage.decryptString(Buffer.from(encrypted, 'base64')).trim();
      return value || null;
    } catch {
      return null;
    }
  }

  setApiKey(key: string): void {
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
    this.write({
      version: 1,
      providerApiKey: {
        encrypted,
        updatedAt: new Date().toISOString(),
      },
    });
  }

  clearApiKey(): void {
    this.write({ version: 1 });
  }

  private read(): StoredSecrets | null {
    try {
      const raw = JSON.parse(fs.readFileSync(this.filePath, 'utf8')) as unknown;
      if (!raw || typeof raw !== 'object') {
        return null;
      }
      const record = raw as Record<string, unknown>;
      const key = record.providerApiKey;
      if (!key || typeof key !== 'object') {
        return { version: 1 };
      }
      const entry = key as Record<string, unknown>;
      if (typeof entry.encrypted !== 'string' || !entry.encrypted) {
        return { version: 1 };
      }
      return {
        version: 1,
        providerApiKey: {
          encrypted: entry.encrypted,
          updatedAt: typeof entry.updatedAt === 'string' ? entry.updatedAt : '',
        },
      };
    } catch {
      return null;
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
