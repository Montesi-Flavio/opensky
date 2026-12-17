import type { RunEvent } from '../shared/rpc';
import { localizeSidecarMessage } from '../shared/i18n/errors';
import { useI18n } from './i18n/I18nProvider';

export function compactJson(value: unknown): string {
  if (value === undefined) {
    return '';
  }
  try {
    return JSON.stringify(value);
  } catch {
    return String(value);
  }
}

export default function EventBody({ event }: { event: RunEvent }) {
  const { locale, t } = useI18n();

  switch (event.type) {
    case 'state':
      return (
        <span className="ev-text">
          {t('event.state', { state: event.state ?? '' })}
        </span>
      );
    case 'tool_call':
      return (
        <span className="ev-text">
          <span className="ev-tool-name">{event.name}</span>
          <span className="ev-mono">{compactJson(event.input)}</span>
        </span>
      );
    case 'tool_result':
      return (
        <span className="ev-text">
          <span className={event.ok ? 'ev-ok' : 'ev-fail'}>
            {event.ok ? t('event.resultOk') : t('event.resultFailed')}
          </span>
          <span>
            {event.text ||
              (event.error ? localizeSidecarMessage(event.error, locale) : '')}
          </span>
        </span>
      );
    case 'frame':
      return (
        <span className="ev-text">
          {t('event.frame', { frameId: event.frameId ?? '' })}
          {event.width && event.height ? ` · ${event.width}×${event.height}` : ''}
        </span>
      );
    case 'approval_request':
      return (
        <span className="ev-text">
          {t('event.approvalRequested', { name: event.name ?? '' })}
          {event.reason ? ` · ${localizeSidecarMessage(event.reason, locale)}` : ''}
        </span>
      );
    case 'approval_resolved':
      return (
        <span className="ev-text">
          {event.allowed ? t('event.approvalAllowed') : t('event.approvalDenied')}
          {event.reason ? ` · ${localizeSidecarMessage(event.reason, locale)}` : ''}
        </span>
      );
    case 'plan_updated':
      return (
        <span className="ev-text">
          {t('event.planUpdated', { count: event.items?.length ?? 0 })}
        </span>
      );
    case 'mark':
      return (
        <span className="ev-text">
          {t('event.mark', { x: event.x ?? 0, y: event.y ?? 0 })}
          {event.label ? ` · ${event.label}` : ''}
        </span>
      );
    case 'guard':
      return (
        <span className="ev-text">
          {t('event.guard', { reason: event.reason ?? '' })}
          {event.text ? ` · ${event.text}` : ''}
        </span>
      );
    case 'context_compacted':
      return (
        <span className="ev-text">
          {t('event.contextCompacted', {
            dropped: event.droppedMessages ?? 0,
            tokens: event.estimatedTokens ?? 0,
          })}
        </span>
      );
    case 'run_end':
      return (
        <span className="ev-text">
          {t('event.finished', { reason: event.finishReason ?? '' })}
          {event.summary ? ` · ${event.summary}` : ''}
          {event.error ? ` · ${localizeSidecarMessage(event.error, locale)}` : ''}
        </span>
      );
    default:
      return <span className="ev-text">{compactJson(event)}</span>;
  }
}
