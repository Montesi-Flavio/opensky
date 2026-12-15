import type { RunEvent } from '../shared/rpc';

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
  switch (event.type) {
    case 'state':
      return <span className="ev-text">state → {event.state}</span>;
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
          <span className={event.ok ? 'ev-ok' : 'ev-fail'}>{event.ok ? 'ok' : 'failed'}</span>
          <span>{event.text || event.error || ''}</span>
        </span>
      );
    case 'frame':
      return (
        <span className="ev-text">
          frame <span className="ev-mono">{event.frameId}</span>
          {event.width && event.height ? ` · ${event.width}×${event.height}` : ''}
        </span>
      );
    case 'approval_request':
      return (
        <span className="ev-text">
          approval requested · <span className="ev-tool-name">{event.name}</span>
          {event.reason ? ` · ${event.reason}` : ''}
        </span>
      );
    case 'approval_resolved':
      return (
        <span className="ev-text">
          approval {event.allowed ? 'allowed' : 'denied'}
          {event.reason ? ` · ${event.reason}` : ''}
        </span>
      );
    case 'plan_updated':
      return <span className="ev-text">plan updated · {event.items?.length ?? 0} items</span>;
    case 'mark':
      return (
        <span className="ev-text">
          mark ({event.x}, {event.y}){event.label ? ` · ${event.label}` : ''}
        </span>
      );
    case 'guard':
      return (
        <span className="ev-text">
          guard · {event.reason} {event.text ? `· ${event.text}` : ''}
        </span>
      );
    case 'context_compacted':
      return (
        <span className="ev-text">
          context compacted · dropped {event.droppedMessages ?? 0} · ~{event.estimatedTokens ?? 0} tokens
        </span>
      );
    case 'run_end':
      return (
        <span className="ev-text">
          finished · <span className="ev-mono">{event.finishReason}</span>
          {event.summary ? ` · ${event.summary}` : ''}
          {event.error ? ` · ${event.error}` : ''}
        </span>
      );
    default:
      return <span className="ev-text">{compactJson(event)}</span>;
  }
}
