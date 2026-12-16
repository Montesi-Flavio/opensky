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
}

/**
 * Stores the realtime provider API key encrypted with Electron safeStorage
 * (DPAPI on Windows, Keychain on macOS, OS keyring/libsecret on Linux). The
 * plaintext key is never written to disk, returned to the renderer, or logged.
 */
export class SecretStore {
  constructor(private readonly filePath: string) {}

  hasLiveApiKey(): boolean {
    return this.entry() !== null;
  }

  getLiveApiKey(): string | null {
    return this.decryptEntry(this.entry());
  }

  setLiveApiKey(key: string): void {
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
      liveApiKey: { encrypted, updatedAt: new Date().toISOString() },
    });
  }

  clearLiveApiKey(): void {
    this.write({ version: 1 });
  }

  private entry(): StoredEntry | null {
    return this.read().liveApiKey ?? null;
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
      const entry = (raw as Record<string, unknown>).liveApiKey;
      if (!entry || typeof entry !== 'object') {
        return { version: 1 };
      }
      const value = entry as Record<string, unknown>;
      if (typeof value.encrypted !== 'string' || !value.encrypted) {
        return { version: 1 };
      }
      return {
        version: 1,
        liveApiKey: {
          encrypted: value.encrypted,
          updatedAt: typeof value.updatedAt === 'string' ? value.updatedAt : '',
        },
      };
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
