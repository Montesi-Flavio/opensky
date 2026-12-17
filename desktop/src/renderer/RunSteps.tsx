import type { RunStep } from '../shared/runModel';
import type { Translate } from '../shared/i18n';
import { localizeSidecarMessage } from '../shared/i18n/errors';
import EventBody from './EventBody';
import { useI18n } from './i18n/I18nProvider';

interface RunStepsProps {
  steps: RunStep[];
  selectedStepId?: string | null;
  onSelectStep?: (stepId: string) => void;
  expandedSteps?: Record<string, boolean>;
  onToggleStep?: (stepId: string) => void;
  emptyText?: string;
}

export function formatStepDuration(ms?: number): string {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) {
    return '—';
  }
  if (ms < 1000) {
    return `${Math.round(ms)}ms`;
  }
  return `${(ms / 1000).toFixed(1)}s`;
}

function stepGlyph(status: RunStep['status']): string {
  switch (status) {
    case 'active':
      return '●';
    case 'waiting':
      return '◷';
    case 'planned':
      return '◇';
    case 'done':
      return '✓';
    case 'failed':
      return '✕';
    case 'denied':
      return '⊘';
    case 'stopped':
      return '■';
    default:
      return '•';
  }
}

function stepTitle(step: RunStep): string {
  return step.status === 'active' || step.status === 'waiting' ? step.activeTitle : step.title;
}

function approvalStateLabel(state: string, t: Translate): string {
  switch (state) {
    case 'pending':
      return t('status.run.pending');
    case 'allowed':
      return t('status.run.allowed');
    case 'denied':
      return t('status.run.denied');
    default:
      return state;
  }
}

export default function RunSteps({
  steps,
  selectedStepId,
  onSelectStep,
  expandedSteps,
  onToggleStep,
  emptyText,
}: RunStepsProps) {
  const { locale, t } = useI18n();
  if (steps.length === 0) {
    return <div className="empty-state">{emptyText ?? t('runSteps.empty')}</div>;
  }

  return (
    <div className="steps-list">
      {steps.map((step) => {
        const selected = selectedStepId === step.id;
        const expanded = Boolean(expandedSteps?.[step.id]);
        const running = step.status === 'active' || step.status === 'waiting';
        return (
          <div
            className={`step-item step-${step.status} ${selected ? 'selected' : ''}`}
            key={step.id}
          >
            <div className="step-row">
              <button
                type="button"
                className="step-main"
                onClick={() => onSelectStep?.(step.id)}
                aria-pressed={selected}
              >
                <span className={`step-glyph glyph-${step.status}`} aria-hidden="true">
                  {stepGlyph(step.status)}
                </span>
                <span className="step-index">{step.index}</span>
                <span className="step-title">{stepTitle(step)}</span>
                {step.status === 'waiting' && (
                  <span className="step-badge waiting">{t('runSteps.badge.waiting')}</span>
                )}
                {step.status === 'planned' && (
                  <span className="step-badge planned">{t('runSteps.badge.planned')}</span>
                )}
                {step.status === 'denied' && (
                  <span className="step-badge denied">{t('runSteps.badge.denied')}</span>
                )}
                {step.status === 'failed' && (
                  <span className="step-badge failed">{t('runSteps.badge.failed')}</span>
                )}
                <span className="step-tool">{step.toolName}</span>
                {step.waitedMs !== undefined && step.waitedMs > 0 && (
                  <span className="step-waited">
                    {t('runSteps.waited', { duration: formatStepDuration(step.waitedMs) })}
                  </span>
                )}
                <span className="step-duration">
                  {running ? '…' : formatStepDuration(step.durationMs)}
                </span>
              </button>
              <button
                type="button"
                className="step-expand"
                onClick={() => onToggleStep?.(step.id)}
                aria-expanded={expanded}
                aria-label={expanded ? t('runSteps.expandHide') : t('runSteps.expandShow')}
              >
                {expanded ? '▾' : '▸'}
              </button>
            </div>
            {expanded && (
              <div className="step-detail">
                <div className="step-detail-grid">
                  <span className="step-detail-label">{t('runSteps.detail.input')}</span>
                  <pre className="step-detail-json">
                    {JSON.stringify(step.input ?? {}, null, 2)}
                  </pre>
                  {(step.output?.text || step.output?.error) && (
                    <>
                      <span className="step-detail-label">{t('runSteps.detail.result')}</span>
                      <div className="step-detail-result">
                        {step.output?.text && <div>{step.output.text}</div>}
                        {step.output?.error && (
                          <div className="ev-fail">
                            {localizeSidecarMessage(step.output.error, locale)}
                          </div>
                        )}
                      </div>
                    </>
                  )}
                  {step.approval && (
                    <>
                      <span className="step-detail-label">{t('runSteps.detail.approval')}</span>
                      <div className="step-detail-result">
                        <span className={`step-approval-state ${step.approval.state}`}>
                          {approvalStateLabel(step.approval.state, t)}
                        </span>
                        {step.approval.reason && (
                          <span>
                            {' '}
                            · {localizeSidecarMessage(step.approval.reason, locale)}
                          </span>
                        )}
                      </div>
                    </>
                  )}
                  {step.frame && (
                    <>
                      <span className="step-detail-label">{t('runSteps.detail.frame')}</span>
                      <div className="step-detail-result ev-mono">
                        {step.frame.frameId ?? t('taskDetail.preview.frameFallback')}
                        {step.frame.width && step.frame.height
                          ? ` · ${step.frame.width}×${step.frame.height}`
                          : ''}
                      </div>
                    </>
                  )}
                </div>
                {step.rawEvents.length > 0 && (
                  <details className="step-raw">
                    <summary>{t('runSteps.rawEvents', { count: step.rawEvents.length })}</summary>
                    <div className="step-raw-list">
                      {step.rawEvents.map((event, index) => (
                        <div
                          className={`event-row event-${event.type}`}
                          key={`${step.id}-raw-${index}`}
                        >
                          <div className="event-time">—</div>
                          <div className="event-type">{event.type}</div>
                          <div className="event-body">
                            <EventBody event={event} />
                          </div>
                        </div>
                      ))}
                    </div>
                  </details>
                )}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
