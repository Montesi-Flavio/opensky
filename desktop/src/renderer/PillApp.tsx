import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { CONFIRM_PILL_DEFAULT_MS, type PillApproval } from '../shared/pill';

const RING_RADIUS = 15;
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS;
const TICK_MS = 100;
const URGENT_MS = 5000;

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

export default function PillApp() {
  const [approval, setApproval] = useState<PillApproval | null>(null);
  const [remainingMs, setRemainingMs] = useState(0);
  const [paused, setPaused] = useState(false);
  const [pending, setPending] = useState<'allow' | 'deny' | null>(null);
  const [error, setError] = useState<string | null>(null);

  const approvalRef = useRef<PillApproval | null>(null);
  const remainingRef = useRef(0);
  const pausedRef = useRef(false);
  const pendingRef = useRef(false);
  const timeoutFiredRef = useRef(false);
  const lastTickRef = useRef(0);
  const stageRef = useRef<HTMLDivElement | null>(null);

  async function settle(allow: boolean): Promise<void> {
    const current = approvalRef.current;
    if (!current || pendingRef.current) {
      return;
    }
    pendingRef.current = true;
    pausedRef.current = false;
    setPaused(false);
    setPending(allow ? 'allow' : 'deny');
    setError(null);
    try {
      const result = await window.pill.confirm(current.requestId, allow);
      if (approvalRef.current?.requestId !== current.requestId) {
        return;
      }
      if (!result.ok) {
        pendingRef.current = false;
        setPending(null);
        setError('Could not confirm this request. Use Deny or Allow to try again.');
      }
    } catch (err) {
      if (approvalRef.current?.requestId !== current.requestId) {
        return;
      }
      pendingRef.current = false;
      setPending(null);
      setError(errorMessage(err) || 'Could not reach the runtime.');
    }
  }

  useEffect(() => {
    const offShow = window.pill.onShow((next) => {
      const total =
        Number.isFinite(next.countdownMs) && next.countdownMs > 0
          ? next.countdownMs
          : CONFIRM_PILL_DEFAULT_MS;
      const normalized: PillApproval = { ...next, countdownMs: total };
      approvalRef.current = normalized;
      remainingRef.current = total;
      pausedRef.current = false;
      pendingRef.current = false;
      timeoutFiredRef.current = false;
      lastTickRef.current = performance.now();
      setApproval(normalized);
      setRemainingMs(total);
      setPaused(false);
      setPending(null);
      setError(null);
    });
    const offHide = window.pill.onHide(() => {
      approvalRef.current = null;
      pendingRef.current = false;
      pausedRef.current = false;
      setApproval(null);
      setPending(null);
    });
    return () => {
      offShow();
      offHide();
    };
  }, []);

  const approvalId = approval?.requestId ?? null;

  useEffect(() => {
    if (!approvalId) {
      return;
    }
    lastTickRef.current = performance.now();
    const timer = window.setInterval(() => {
      if (!approvalRef.current || pendingRef.current) {
        return;
      }
      const now = performance.now();
      const delta = Math.max(0, now - lastTickRef.current);
      lastTickRef.current = now;
      if (pausedRef.current) {
        return;
      }
      const next = Math.max(0, remainingRef.current - delta);
      remainingRef.current = next;
      setRemainingMs(next);
      if (next <= 0 && !timeoutFiredRef.current) {
        timeoutFiredRef.current = true;
        void settle(false);
      }
    }, TICK_MS);
    return () => window.clearInterval(timer);
  }, [approvalId]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!approvalRef.current) {
        return;
      }
      if (event.key === 'Escape') {
        event.preventDefault();
        if (!event.repeat) {
          void settle(false);
        }
        return;
      }
      if (event.key === 'Enter') {
        const target = event.target;
        if (target instanceof HTMLElement && target.closest('button')) {
          return;
        }
        event.preventDefault();
        if (!event.repeat) {
          void settle(true);
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  useLayoutEffect(() => {
    const stage = stageRef.current;
    if (!stage || !approvalId) {
      return;
    }
    const report = () => {
      const height = Math.ceil(stage.getBoundingClientRect().height);
      if (height > 0) {
        window.pill.resize(height);
      }
    };
    report();
    const observer = new ResizeObserver(report);
    observer.observe(stage);
    return () => observer.disconnect();
  }, [approvalId]);

  if (!approval) {
    return null;
  }

  const total = Math.max(1, approval.countdownMs);
  const fraction = Math.max(0, Math.min(1, remainingMs / total));
  const secondsLeft = Math.max(0, Math.ceil(remainingMs / 1000));
  const urgent = remainingMs > 0 && remainingMs <= URGENT_MS;
  const dashOffset = RING_CIRCUMFERENCE * (1 - fraction);
  const reason = approval.reason || 'Confirm this side-effect action before it runs.';

  function handleMouseEnter(): void {
    if (!approvalRef.current || pendingRef.current) {
      return;
    }
    pausedRef.current = true;
    lastTickRef.current = performance.now();
    setPaused(true);
  }

  function handleMouseLeave(): void {
    if (!approvalRef.current) {
      return;
    }
    pausedRef.current = false;
    lastTickRef.current = performance.now();
    setPaused(false);
  }

  return (
    <div
      className="pill-stage"
      ref={stageRef}
      data-pill-request={approval.requestId}
    >
      <div
        className={[
          'pill-card',
          paused ? 'is-paused' : '',
          urgent ? 'is-urgent' : '',
          pending ? 'is-confirming' : '',
        ]
          .filter(Boolean)
          .join(' ')}
        role="alertdialog"
        aria-label="Approval required"
        onMouseEnter={handleMouseEnter}
        onMouseLeave={handleMouseLeave}
      >
        <div className="pill-main">
          <div
            className="pill-countdown"
            role="timer"
            aria-label={`${secondsLeft} seconds remaining`}
            data-remaining-ms={Math.round(remainingMs)}
            data-total-ms={Math.round(total)}
          >
            <svg className="pill-ring" viewBox="0 0 36 36" aria-hidden="true">
              <circle className="pill-ring-track" cx="18" cy="18" r={RING_RADIUS} />
              <circle
                className="pill-ring-progress"
                cx="18"
                cy="18"
                r={RING_RADIUS}
                style={{
                  strokeDasharray: RING_CIRCUMFERENCE,
                  strokeDashoffset: dashOffset,
                }}
              />
            </svg>
            <span className="pill-countdown-value">{secondsLeft}</span>
          </div>
          <div className="pill-copy">
            <div className="pill-kicker">
              <span>Review required</span>
              {paused && (
                <span className="pill-paused" role="status">
                  Paused
                </span>
              )}
            </div>
            <div className="pill-title" title={approval.action}>
              {approval.action}
            </div>
            <div className="pill-reason" title={reason}>
              {reason}
            </div>
          </div>
        </div>
        <div className="pill-actions">
          <span className="pill-hint">Hover pauses · Enter allows · Esc denies</span>
          <button
            type="button"
            className="pill-deny"
            disabled={pending !== null}
            onClick={() => void settle(false)}
          >
            {pending === 'deny' ? 'Denying…' : 'Deny'}
          </button>
          <button
            type="button"
            className="pill-allow"
            disabled={pending !== null}
            onClick={() => void settle(true)}
          >
            {pending === 'allow' ? 'Allowing…' : 'Allow'}
          </button>
        </div>
        {error && (
          <div className="pill-error" role="alert">
            {error}
          </div>
        )}
      </div>
    </div>
  );
}
