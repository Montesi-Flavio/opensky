import { useEffect, useRef, useState } from 'react';
import type {
  OverlayAction,
  OverlayActionResult,
  OverlayMark,
} from '../shared/overlay';
import type { ActionFeedbackMode } from '../shared/settings';
import OverlayActionItem from './OverlayActionItem';

interface Viewport {
  width: number;
  height: number;
}

function OverlayLabel({
  text,
  x,
  y,
  viewport,
}: {
  text: string;
  x: number;
  y: number;
  viewport: Viewport;
}) {
  const flipLeft = x > viewport.width - 280;
  const below = y < 64;
  return (
    <span
      className={`overlay-label ${flipLeft ? 'flip-left' : ''} ${below ? 'below' : ''}`}
    >
      {text}
    </span>
  );
}

export default function OverlayApp() {
  const [marks, setMarks] = useState<OverlayMark[]>([]);
  const [leaving, setLeaving] = useState<Record<string, boolean>>({});
  const [actions, setActions] = useState<OverlayAction[]>([]);
  const [results, setResults] = useState<Record<string, OverlayActionResult>>({});
  const [viewport, setViewport] = useState<Viewport>(() => ({
    width: window.innerWidth,
    height: window.innerHeight,
  }));
  const [feedbackMode, setFeedbackMode] = useState<ActionFeedbackMode>(
    () => window.overlay.actionFeedback,
  );
  const [prefersReduced, setPrefersReduced] = useState<boolean>(() => {
    return (
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(prefers-reduced-motion: reduce)').matches
    );
  });
  const marksRef = useRef<OverlayMark[]>([]);
  const actionsRef = useRef<OverlayAction[]>([]);
  const removalTimers = useRef(new Map<string, number>());
  marksRef.current = marks;
  actionsRef.current = actions;

  function scheduleRemove(ids: string[]): void {
    if (ids.length === 0) {
      return;
    }
    setLeaving((previous) => {
      const next = { ...previous };
      for (const id of ids) {
        next[id] = true;
      }
      return next;
    });
    for (const id of ids) {
      if (removalTimers.current.has(id)) {
        continue;
      }
      const timer = window.setTimeout(() => {
        removalTimers.current.delete(id);
        setMarks((previous) => previous.filter((mark) => mark.id !== id));
        setLeaving((previous) => {
          if (!previous[id]) {
            return previous;
          }
          const next = { ...previous };
          delete next[id];
          return next;
        });
      }, 190);
      removalTimers.current.set(id, timer);
    }
  }

  useEffect(() => {
    const onResize = () => {
      setViewport({ width: window.innerWidth, height: window.innerHeight });
    };
    window.addEventListener('resize', onResize);
    const offMark = window.overlay.onMark((mark) => {
      const pending = removalTimers.current.get(mark.id);
      if (pending) {
        window.clearTimeout(pending);
        removalTimers.current.delete(mark.id);
      }
      setLeaving((previous) => {
        if (!previous[mark.id]) {
          return previous;
        }
        const next = { ...previous };
        delete next[mark.id];
        return next;
      });
      setMarks((previous) => [...previous.filter((item) => item.id !== mark.id), mark]);
    });
    const offClear = window.overlay.onClear((clear) => {
      const ids = clear.all
        ? marksRef.current.map((mark) => mark.id)
        : (clear.ids ?? []);
      scheduleRemove(ids);
    });
    const offAction = window.overlay.onAction((action) => {
      setActions((previous) => [
        ...previous.filter((item) => item.id !== action.id),
        action,
      ]);
      setResults((previous) => {
        if (!(action.id in previous)) {
          return previous;
        }
        const next = { ...previous };
        delete next[action.id];
        return next;
      });
    });
    const offActionResult = window.overlay.onActionResult((result) => {
      setResults((previous) => ({ ...previous, [result.id]: result }));
    });
    const offActionClear = window.overlay.onActionClear((clear) => {
      if (clear.all) {
        setActions([]);
        setResults({});
        return;
      }
      const ids = new Set(clear.ids ?? []);
      if (ids.size === 0) {
        return;
      }
      setActions((previous) => previous.filter((action) => !ids.has(action.id)));
      setResults((previous) => {
        const next: Record<string, OverlayActionResult> = {};
        for (const [id, result] of Object.entries(previous)) {
          if (!ids.has(id)) {
            next[id] = result;
          }
        }
        return next;
      });
    });
    return () => {
      window.removeEventListener('resize', onResize);
      offMark();
      offClear();
      offAction();
      offActionResult();
      offActionClear();
      for (const timer of removalTimers.current.values()) {
        window.clearTimeout(timer);
      }
      removalTimers.current.clear();
    };
  }, []);

  useEffect(() => {
    const offFeedback = window.overlay.onActionFeedbackChange(setFeedbackMode);
    const media =
      typeof window.matchMedia === 'function'
        ? window.matchMedia('(prefers-reduced-motion: reduce)')
        : null;
    const onMediaChange = () => setPrefersReduced(Boolean(media?.matches));
    media?.addEventListener?.('change', onMediaChange);
    return () => {
      offFeedback();
      media?.removeEventListener?.('change', onMediaChange);
    };
  }, []);

  const effectiveMotion: 'full' | 'subtle' | 'off' =
    feedbackMode === 'auto' ? (prefersReduced ? 'subtle' : 'full') : feedbackMode;

  return (
    <div className={`overlay-root motion-${effectiveMotion}`}>
      {marks.map((mark) => {
        const tone = mark.tone ?? (mark.kind === 'mark' ? 'note' : 'action');
        const leavingClass = leaving[mark.id] ? ' leaving' : '';
        const label = mark.label?.trim();
        if (mark.kind === 'drag' && mark.toX !== undefined && mark.toY !== undefined) {
          const midX = (mark.x + mark.toX) / 2;
          const midY = (mark.y + mark.toY) / 2;
          return (
            <div key={mark.id} className={`overlay-drag tone-${tone}${leavingClass}`}>
              <svg
                className="overlay-drag-svg"
                width={viewport.width}
                height={viewport.height}
                aria-hidden="true"
              >
                <line
                  className="overlay-drag-line"
                  x1={mark.x}
                  y1={mark.y}
                  x2={mark.toX}
                  y2={mark.toY}
                />
                <circle className="overlay-drag-dot" cx={mark.x} cy={mark.y} r={5} />
                <circle className="overlay-drag-dot" cx={mark.toX} cy={mark.toY} r={5} />
              </svg>
              {label && (
                <div
                  className="overlay-drag-label"
                  style={{ left: midX, top: midY }}
                >
                  <OverlayLabel text={label} x={midX} y={midY} viewport={viewport} />
                </div>
              )}
            </div>
          );
        }
        const flipLeft = mark.x > viewport.width - 280;
        const below = mark.y < 64;
        return (
          <div
            key={mark.id}
            className={`overlay-mark overlay-${mark.kind} tone-${tone}${flipLeft ? ' flip-left' : ''}${below ? ' below' : ''}${leavingClass}`}
            style={{ left: mark.x, top: mark.y }}
          >
            <span className="overlay-ring primary" aria-hidden="true" />
            {mark.kind !== 'mark' && (
              <span className="overlay-ring secondary" aria-hidden="true" />
            )}
            <span className="overlay-core" aria-hidden="true" />
            {label && (
              <span className="overlay-label">{label}</span>
            )}
          </div>
        );
      })}
      {effectiveMotion !== 'off' &&
        actions.map((action) => (
          <OverlayActionItem
            key={action.id}
            action={action}
            result={results[action.id]}
            viewport={viewport}
            motion={effectiveMotion === 'subtle' ? 'subtle' : 'full'}
          />
        ))}
    </div>
  );
}
