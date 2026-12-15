import type { RunStep } from '../shared/runModel';
import EventBody from './EventBody';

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

export default function RunSteps({
  steps,
  selectedStepId,
  onSelectStep,
  expandedSteps,
  onToggleStep,
  emptyText = 'No steps yet.',
}: RunStepsProps) {
  if (steps.length === 0) {
    return <div className="empty-state">{emptyText}</div>;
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
                {step.status === 'waiting' && <span className="step-badge waiting">waiting</span>}
                {step.status === 'planned' && <span className="step-badge planned">planned</span>}
                {step.status === 'denied' && <span className="step-badge denied">denied</span>}
                {step.status === 'failed' && <span className="step-badge failed">failed</span>}
                <span className="step-tool">{step.toolName}</span>
                {step.waitedMs !== undefined && step.waitedMs > 0 && (
                  <span className="step-waited">waited {formatStepDuration(step.waitedMs)}</span>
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
                aria-label={expanded ? 'Hide step details' : 'Show step details'}
              >
                {expanded ? '▾' : '▸'}
              </button>
            </div>
            {expanded && (
              <div className="step-detail">
                <div className="step-detail-grid">
                  <span className="step-detail-label">Input</span>
                  <pre className="step-detail-json">
                    {JSON.stringify(step.input ?? {}, null, 2)}
                  </pre>
                  {(step.output?.text || step.output?.error) && (
                    <>
                      <span className="step-detail-label">Result</span>
                      <div className="step-detail-result">
                        {step.output?.text && <div>{step.output.text}</div>}
                        {step.output?.error && <div className="ev-fail">{step.output.error}</div>}
                      </div>
                    </>
                  )}
                  {step.approval && (
                    <>
                      <span className="step-detail-label">Approval</span>
                      <div className="step-detail-result">
                        <span className={`step-approval-state ${step.approval.state}`}>
                          {step.approval.state}
                        </span>
                        {step.approval.reason && <span> · {step.approval.reason}</span>}
                      </div>
                    </>
                  )}
                  {step.frame && (
                    <>
                      <span className="step-detail-label">Frame</span>
                      <div className="step-detail-result ev-mono">
                        {step.frame.frameId ?? 'frame'}
                        {step.frame.width && step.frame.height
                          ? ` · ${step.frame.width}×${step.frame.height}`
                          : ''}
                      </div>
                    </>
                  )}
                </div>
                {step.rawEvents.length > 0 && (
                  <details className="step-raw">
                    <summary>Raw events ({step.rawEvents.length})</summary>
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
