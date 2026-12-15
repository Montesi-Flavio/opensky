import { useEffect, useState } from 'react';
import type { ModelCheckResult } from '../shared/rpc';
import type { AppSettings, SettingsSnapshot } from '../shared/settings';

interface SettingsModalProps {
  open: boolean;
  snapshot: SettingsSnapshot | null;
  platform: string;
  sidecarAlive: boolean;
  running: boolean;
  voiceBusy: boolean;
  onClose: () => void;
  onSaved: (snapshot: SettingsSnapshot) => void;
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function formatCheck(result: ModelCheckResult): string {
  if (!result.ok) {
    return result.detail ? `check failed · ${result.detail}` : 'check failed';
  }
  const parts = [result.available ? 'available' : 'unavailable'];
  parts.push(
    result.vision === true ? 'vision' : result.vision === false ? 'no vision' : 'vision unknown',
  );
  parts.push(`${result.latencyMs}ms`);
  return parts.join(' · ');
}

export default function SettingsModal({
  open,
  snapshot,
  platform,
  sidecarAlive,
  running,
  voiceBusy,
  onClose,
  onSaved,
}: SettingsModalProps) {
  const [form, setForm] = useState<AppSettings | null>(null);
  const [saving, setSaving] = useState(false);
  const [checking, setChecking] = useState(false);
  const [checkResult, setCheckResult] = useState<ModelCheckResult | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (open && snapshot) {
      setForm({ ...snapshot.settings });
      setError(null);
      setCheckResult(null);
    }
  }, [open, snapshot]);

  if (!open) {
    return null;
  }

  function update<K extends keyof AppSettings>(key: K, value: AppSettings[K]) {
    setForm((previous) => (previous ? { ...previous, [key]: value } : previous));
  }

  async function handleCheck() {
    if (!sidecarAlive || checking) {
      return;
    }
    setChecking(true);
    setError(null);
    try {
      setCheckResult(await window.dive.checkModel());
    } catch (err) {
      setCheckResult(null);
      setError(errorMessage(err));
    } finally {
      setChecking(false);
    }
  }

  async function handleSave() {
    if (!form || saving) {
      return;
    }
    setSaving(true);
    setError(null);
    try {
      const next = await window.dive.saveSettings(form);
      onSaved(next);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSaving(false);
    }
  }

  const disabledSave = !form || saving || running || voiceBusy;
  const whisperAvailable = snapshot?.whisper.available ?? false;
  const envOverrides = snapshot?.envOverrides ?? [];
  const pttSupported = platform === 'win32';

  return (
    <div className="modal-backdrop" role="presentation">
      <div className="modal settings-modal" role="dialog" aria-modal="true" aria-label="Settings">
        <div className="modal-header">
          <div>
            <div className="modal-title">Settings</div>
            <div className="modal-subtitle">Saved to userData/settings.json; secrets stay in env vars</div>
          </div>
          <button type="button" className="small-button" onClick={onClose} disabled={saving}>
            Close
          </button>
        </div>

        {!form ? (
          <div className="empty-state">Loading settings…</div>
        ) : (
          <div className="modal-body">
            {envOverrides.length > 0 && (
              <div className="notice-banner">
                Environment overrides active: <span className="ev-mono">{envOverrides.join(', ')}</span>
              </div>
            )}
            {error && <div className="error-banner">{error}</div>}

            <section className="settings-section">
              <div className="settings-section-title">Model</div>
              <div className="settings-grid">
                <label>
                  <span>Protocol</span>
                  <select
                    value={form.provider}
                    onChange={(e) => update('provider', e.target.value as AppSettings['provider'])}
                  >
                    <option value="mock">mock</option>
                    <option value="openai-compatible">openai-compatible</option>
                    <option value="anthropic-compatible">anthropic-compatible</option>
                  </select>
                </label>
                <label>
                  <span>Base URL</span>
                  <input
                    type="text"
                    value={form.baseUrl}
                    onChange={(e) => update('baseUrl', e.target.value)}
                    placeholder="https://api.deepseek.com/v1"
                  />
                </label>
                <label>
                  <span>Model</span>
                  <input
                    type="text"
                    value={form.model}
                    onChange={(e) => update('model', e.target.value)}
                    placeholder="deepseek-flash"
                  />
                </label>
                <label>
                  <span>API key env name</span>
                  <input
                    type="text"
                    value={form.apiKeyEnv}
                    onChange={(e) => update('apiKeyEnv', e.target.value)}
                    placeholder="ICODE_DIVE_API_KEY"
                  />
                </label>
                <label>
                  <span>Auth scheme (Anthropic)</span>
                  <select
                    value={form.authScheme}
                    onChange={(e) => update('authScheme', e.target.value as AppSettings['authScheme'])}
                  >
                    <option value="x-api-key">x-api-key</option>
                    <option value="bearer">bearer</option>
                  </select>
                </label>
                <label>
                  <span>Anthropic version</span>
                  <input
                    type="text"
                    value={form.anthropicVersion}
                    onChange={(e) => update('anthropicVersion', e.target.value)}
                  />
                </label>
                <label>
                  <span>Max tokens</span>
                  <input
                    type="number"
                    min={1}
                    value={form.maxTokens}
                    onChange={(e) => update('maxTokens', Number(e.target.value))}
                  />
                </label>
              </div>
              <div className="settings-inline">
                <button
                  type="button"
                  className="small-button"
                  onClick={handleCheck}
                  disabled={!sidecarAlive || checking}
                >
                  {checking ? 'Checking…' : 'Check current model'}
                </button>
                {checkResult && (
                  <span
                    className={`model-check-result ${checkResult.ok && checkResult.available ? 'ok' : 'fail'}`}
                    title={checkResult.detail ?? ''}
                  >
                    {formatCheck(checkResult)}
                  </span>
                )}
                <span className="settings-hint">Uses the currently running sidecar config</span>
              </div>
            </section>

            <section className="settings-section">
              <div className="settings-section-title">Voice / Speech-to-text</div>
              <div className="settings-grid">
                <label>
                  <span>STT provider</span>
                  <select
                    value={form.sttProvider}
                    onChange={(e) => update('sttProvider', e.target.value as AppSettings['sttProvider'])}
                  >
                    <option value="auto">auto (local whisper when available)</option>
                    <option value="mock">mock</option>
                    <option value="local-whisper" disabled={!whisperAvailable}>
                      local-whisper{whisperAvailable ? '' : ' (not installed)'}
                    </option>
                    <option value="openai-compatible">openai-compatible</option>
                  </select>
                </label>
                <label>
                  <span>STT language</span>
                  <input
                    type="text"
                    value={form.sttLanguage}
                    onChange={(e) => update('sttLanguage', e.target.value)}
                    placeholder="auto / zh / en"
                  />
                </label>
                <label>
                  <span>STT base URL</span>
                  <input
                    type="text"
                    value={form.sttBaseUrl}
                    onChange={(e) => update('sttBaseUrl', e.target.value)}
                    placeholder="http://127.0.0.1:8080/v1"
                  />
                </label>
                <label>
                  <span>STT model</span>
                  <input
                    type="text"
                    value={form.sttModel}
                    onChange={(e) => update('sttModel', e.target.value)}
                    placeholder="whisper-large-v3-turbo"
                  />
                </label>
              </div>
              <div className="settings-hint">
                Local whisper:{' '}
                {whisperAvailable
                  ? `available${snapshot?.whisper.model ? ` · ${snapshot.whisper.model}` : ''}`
                  : 'not installed (run sidecar/scripts/fetch-whisper.mjs)'}
              </div>
            </section>

            <section className="settings-section">
              <div className="settings-section-title">Behavior</div>
              <div className="settings-grid">
                <label>
                  <span>Policy mode</span>
                  <select
                    value={form.policy}
                    onChange={(e) => update('policy', e.target.value as AppSettings['policy'])}
                  >
                    <option value="review">review</option>
                    <option value="auto">auto</option>
                    <option value="dry-run">dry-run</option>
                  </select>
                </label>
              </div>
              <label className="checkbox-row">
                <input
                  type="checkbox"
                  checked={form.autoSubmitVoice}
                  onChange={(e) => update('autoSubmitVoice', e.target.checked)}
                />
                <span>Automatically submit voice transcripts</span>
              </label>
              <label className="checkbox-row">
                <input
                  type="checkbox"
                  checked={form.pttEnabled}
                  disabled={!pttSupported}
                  onChange={(e) => update('pttEnabled', e.target.checked)}
                />
                <span>
                  Enable global push-to-talk{pttSupported ? '' : ' (Windows-only hook)'}
                </span>
              </label>
            </section>

            <div className="modal-footer">
              {running || voiceBusy ? (
                <span className="settings-hint">Wait for the active task or voice session to finish before saving.</span>
              ) : (
                <span className="settings-hint">Saving restarts the sidecar.</span>
              )}
              <div className="modal-actions">
                <button type="button" className="small-button" onClick={onClose} disabled={saving}>
                  Cancel
                </button>
                <button
                  type="button"
                  className="primary-button"
                  onClick={handleSave}
                  disabled={disabledSave}
                >
                  {saving ? 'Restarting…' : 'Save & restart sidecar'}
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
