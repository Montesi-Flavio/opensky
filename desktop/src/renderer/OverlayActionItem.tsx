import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from 'react';
import type {
  OverlayAction,
  OverlayActionResult,
  OverlayRect,
} from '../shared/overlay';
import { formatKeycap } from '../shared/actionVisuals';
import { useI18n } from './i18n/I18nProvider';

interface Viewport {
  width: number;
  height: number;
}

interface OverlayActionItemProps {
  action: OverlayAction;
  result?: OverlayActionResult;
  viewport: Viewport;
}

interface Point {
  x: number;
  y: number;
}

interface RippleSpec {
  x: number;
  y: number;
  delay: number;
  size: number;
}

interface TrailPoint {
  x: number;
  y: number;
  t: number;
}

const TRAIL_MS = 320;

function easeOutCubic(t: number): number {
  return 1 - Math.pow(1 - t, 3);
}

function easeInOutCubic(t: number): number {
  return t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2;
}

function resultTone(result: OverlayActionResult | null): 'green' | 'amber' | 'red' {
  if (!result) {
    return 'amber';
  }
  if (result.outcome === 'success') {
    return 'green';
  }
  if (result.outcome === 'warning') {
    return 'amber';
  }
  return 'red';
}

function baseResultDelay(action: OverlayAction): number {
  switch (action.kind) {
    case 'click':
      return 480;
    case 'scroll':
      return 600;
    case 'drag':
      return Math.max(120, action.durationMs ?? 400) + 180;
    case 'type':
      return Math.max(360, action.durationMs ?? 700);
    case 'press':
      return Math.max(320, action.durationMs ?? 600);
    case 'open':
      return 320;
    case 'approval':
      return 0;
  }
}

function labelPlacement(
  x: number,
  y: number,
  viewport: Viewport,
): { left: number; top: number; flipLeft: boolean } {
  const flipLeft = x > viewport.width - 280;
  const left = flipLeft ? x - 18 : x + 18;
  let top = y - 42;
  if (top < 12) {
    top = y + 24;
  }
  return { left, top: Math.max(10, top), flipLeft };
}

function hudPlacement(
  x: number,
  y: number,
  viewport: Viewport,
  widthGuess: number,
  heightGuess: number,
  offset = 22,
): { left: number; top: number } {
  let left = x + offset;
  if (left + widthGuess > viewport.width - 12) {
    left = x - offset - widthGuess;
  }
  let top = y + 26;
  if (top + heightGuess > viewport.height - 12) {
    top = y - offset - heightGuess;
  }
  return { left: Math.max(10, left), top: Math.max(10, top) };
}

function KeyboardIcon() {
  return (
    <svg className="action-hud-kb" viewBox="0 0 24 24" aria-hidden="true">
      <rect x="3" y="6" width="18" height="12" rx="2.5" />
      <path d="M7 10h.01M10.5 10h.01M14 10h.01M17 10h.01M8 14h8" />
    </svg>
  );
}

function ResultGlyph({ outcome }: { outcome: OverlayActionResult['outcome'] }) {
  if (outcome === 'success') {
    return (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M5 12.5l4.5 4.5L19 7.5" />
      </svg>
    );
  }
  if (outcome === 'warning') {
    return (
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <path d="M12 6v8" />
        <path d="M12 17.5v.5" />
      </svg>
    );
  }
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M7 7l10 10M17 7L7 17" />
    </svg>
  );
}

function scrollRotation(direction: string | undefined): number {
  switch ((direction ?? 'down').toLowerCase()) {
    case 'up':
      return 180;
    case 'left':
      return 90;
    case 'right':
      return -90;
    default:
      return 0;
  }
}

export default function OverlayActionItem({
  action,
  result,
  viewport,
}: OverlayActionItemProps) {
  const { t } = useI18n();
  const haloRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const startedAtRef = useRef(Date.now());
  const [typed, setTyped] = useState('');
  const [activeKey, setActiveKey] = useState<number | null>(null);
  const [pressed, setPressed] = useState(false);
  const [holding, setHolding] = useState(false);
  const [badge, setBadge] = useState<string | null>(null);
  const [shownResult, setShownResult] = useState<OverlayActionResult | null>(null);
  const [fading, setFading] = useState(false);

  const dragStart: Point | null =
    action.kind === 'drag'
      ? {
          x: action.fromX ?? action.x,
          y: action.fromY ?? action.y,
        }
      : null;
  const dragEnd: Point | null =
    action.kind === 'drag'
      ? {
          x: action.toX ?? action.x,
          y: action.toY ?? action.y,
        }
      : null;
  const focus: Point =
    action.kind === 'drag' && dragEnd ? dragEnd : { x: action.x, y: action.y };
  const labelAnchor: Point =
    action.kind === 'approval' && action.bounds
      ? { x: action.bounds.x + action.bounds.width / 2, y: action.bounds.y }
      : focus;

  const effectiveTone: 'cyan' | 'amber' | 'red' | 'green' = shownResult
    ? resultTone(shownResult)
    : action.kind === 'approval'
      ? 'amber'
      : 'cyan';
  const resultToneName = shownResult ? resultTone(shownResult) : 'amber';
  const busy = action.kind === 'approval' && !shownResult;

  // Move the halo along the real cursor path and draw its fading trail.
  useLayoutEffect(() => {
    const halo = haloRef.current;
    if (!halo) {
      return;
    }
    const canvas = canvasRef.current;
    const ctx = canvas?.getContext('2d') ?? null;
    const dpr = window.devicePixelRatio || 1;
    if (canvas && ctx) {
      canvas.width = Math.max(1, Math.round(viewport.width * dpr));
      canvas.height = Math.max(1, Math.round(viewport.height * dpr));
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, viewport.width, viewport.height);
    }
    const renderAt = (x: number, y: number) => {
      halo.style.transform = `translate3d(${x}px, ${y}px, 0)`;
    };
    const reducedMotion =
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(prefers-reduced-motion: reduce)').matches;

    let startX = action.x;
    let startY = action.y;
    let endX = action.x;
    let endY = action.y;
    let duration = 0;
    let easing: (t: number) => number = easeOutCubic;
    if (action.kind === 'drag' && dragStart && dragEnd) {
      startX = dragStart.x;
      startY = dragStart.y;
      endX = dragEnd.x;
      endY = dragEnd.y;
      duration = Math.max(50, action.durationMs ?? 400);
      easing = easeInOutCubic;
    } else if (action.kind === 'click' || action.kind === 'scroll') {
      if (action.cursorX !== undefined && action.cursorY !== undefined) {
        startX = action.cursorX;
        startY = action.cursorY;
      }
      endX = action.x;
      endY = action.y;
      duration = Math.max(0, action.durationMs ?? 180);
      easing = easeOutCubic;
    }
    const distance = Math.hypot(endX - startX, endY - startY);
    if (duration <= 0 || distance < 0.5 || reducedMotion) {
      renderAt(endX, endY);
      return;
    }

    let raf = 0;
    let movementDone = false;
    const trail: TrailPoint[] = [];
    const t0 = performance.now();
    trail.push({ x: startX, y: startY, t: t0 });
    renderAt(startX, startY);

    const drawTrail = (now: number) => {
      const cutoff = now - TRAIL_MS;
      while (trail.length > 0 && trail[0].t < cutoff) {
        trail.shift();
      }
      if (!ctx) {
        return;
      }
      ctx.clearRect(0, 0, viewport.width, viewport.height);
      if (trail.length < 2) {
        return;
      }
      ctx.lineCap = 'round';
      ctx.lineJoin = 'round';
      for (let i = 1; i < trail.length; i++) {
        const a = trail[i - 1];
        const b = trail[i];
        const life = Math.max(0, 1 - (now - b.t) / TRAIL_MS);
        const width = 1.2 + life * 2.6;
        ctx.strokeStyle = `rgba(56, 189, 248, ${0.12 + life * 0.55})`;
        ctx.shadowColor = 'rgba(56, 189, 248, 0.6)';
        ctx.shadowBlur = 8 * life;
        ctx.lineWidth = width;
        ctx.beginPath();
        ctx.moveTo(a.x, a.y);
        ctx.lineTo(b.x, b.y);
        ctx.stroke();
      }
      ctx.shadowBlur = 0;
    };

    const frame = (now: number) => {
      if (!movementDone) {
        const p = Math.min(1, Math.max(0, (now - t0) / duration));
        const eased = easing(p);
        const x = startX + (endX - startX) * eased;
        const y = startY + (endY - startY) * eased;
        renderAt(x, y);
        trail.push({ x, y, t: now });
        if (p >= 1) {
          movementDone = true;
          renderAt(endX, endY);
        }
      }
      drawTrail(now);
      if (!movementDone || trail.length > 1) {
        raf = requestAnimationFrame(frame);
      }
    };
    raf = requestAnimationFrame(frame);
    return () => {
      cancelAnimationFrame(raf);
      if (ctx) {
        ctx.clearRect(0, 0, viewport.width, viewport.height);
      }
    };
  }, [action, viewport.height, viewport.width]);

  // Press/release pulse, drag hold and cursor badge.
  useEffect(() => {
    const timers: number[] = [];
    setPressed(false);
    setHolding(false);
    setBadge(null);
    if (action.kind === 'click') {
      const start = Math.max(0, action.durationMs ?? 180);
      const count = action.count === 2 ? 2 : 1;
      for (let i = 0; i < count; i++) {
        const at = start + i * 160;
        timers.push(window.setTimeout(() => setPressed(true), at));
        timers.push(window.setTimeout(() => setPressed(false), at + 90));
      }
      const button = (action.button ?? 'left').toLowerCase();
      if (count === 2) {
        timers.push(window.setTimeout(() => setBadge('2×'), start));
        timers.push(window.setTimeout(() => setBadge(null), start + 900));
      } else if (button === 'right' || button === 'middle') {
        const text = t(
          button === 'right' ? 'overlay.action.badge.right' : 'overlay.action.badge.middle',
        );
        timers.push(window.setTimeout(() => setBadge(text), start));
        timers.push(window.setTimeout(() => setBadge(null), start + 950));
      }
    } else if (action.kind === 'drag') {
      const holdMs = Math.max(180, action.durationMs ?? 400);
      timers.push(
        window.setTimeout(() => {
          setHolding(true);
          setBadge(t('overlay.action.hold'));
        }, 0),
      );
      timers.push(window.setTimeout(() => setBadge(null), holdMs));
      timers.push(window.setTimeout(() => setHolding(false), holdMs));
    }
    return () => {
      for (const timer of timers) {
        window.clearTimeout(timer);
      }
    };
  }, [action, t]);

  // Typing HUD stream.
  useEffect(() => {
    if (action.kind !== 'type') {
      return;
    }
    const chars = Array.from(action.text ?? '');
    setTyped('');
    if (chars.length === 0) {
      return;
    }
    const total = Math.max(
      250,
      Math.min(1800, action.durationMs ?? Math.max(450, chars.length * 36)),
    );
    const started = performance.now();
    const timer = window.setInterval(() => {
      const progress = Math.min(1, (performance.now() - started) / total);
      const count = Math.max(1, Math.round(chars.length * progress));
      setTyped(chars.slice(0, count).join(''));
      if (progress >= 1) {
        window.clearInterval(timer);
      }
    }, 32);
    return () => window.clearInterval(timer);
  }, [action]);

  // Sequential keycap presses.
  useEffect(() => {
    if (action.kind !== 'press') {
      setActiveKey(null);
      return;
    }
    const keys = action.keys ?? [];
    const timers: number[] = [];
    let delay = 60;
    keys.forEach((_, index) => {
      timers.push(window.setTimeout(() => setActiveKey(index), delay));
      timers.push(
        window.setTimeout(
          () => setActiveKey((current) => (current === index ? null : current)),
          delay + 100,
        ),
      );
      delay += 165;
    });
    return () => {
      for (const timer of timers) {
        window.clearTimeout(timer);
      }
    };
  }, [action]);

  // Hold the result until the action animation has had time to read.
  useEffect(() => {
    if (!result) {
      return;
    }
    const delay = Math.max(0, baseResultDelay(action) - (Date.now() - startedAtRef.current));
    const timer = window.setTimeout(() => setShownResult(result), delay);
    return () => window.clearTimeout(timer);
  }, [action, result]);

  useEffect(() => {
    if (!shownResult) {
      return;
    }
    const timer = window.setTimeout(() => setFading(true), 1500);
    return () => window.clearTimeout(timer);
  }, [shownResult]);

  const ripples: RippleSpec[] = [];
  if (action.kind === 'click') {
    const start = Math.max(0, action.durationMs ?? 180);
    const button = (action.button ?? 'left').toLowerCase();
    const size = action.count === 2 ? 62 : button === 'right' ? 54 : 58;
    if (action.count === 2) {
      ripples.push({ x: action.x, y: action.y, delay: start, size });
      ripples.push({ x: action.x, y: action.y, delay: start + 150, size });
    } else {
      ripples.push({ x: action.x, y: action.y, delay: start, size });
    }
  } else if (action.kind === 'drag' && dragStart && dragEnd) {
    const duration = Math.max(50, action.durationMs ?? 400);
    ripples.push({ x: dragStart.x, y: dragStart.y, delay: 0, size: 46 });
    ripples.push({ x: dragEnd.x, y: dragEnd.y, delay: duration, size: 66 });
  } else if (action.kind === 'open') {
    ripples.push({ x: action.x, y: action.y, delay: 80, size: 52 });
  }

  const typedChars = Array.from(typed);
  const visibleTyped =
    typedChars.length > 42 ? `…${typedChars.slice(-41).join('')}` : typed;
  const keys = action.keys ?? [];
  const activeLabel = action.kind === 'type' ? '' : action.label;
  const labelText = shownResult ? shownResult.label : activeLabel;
  const label = labelText ? labelPlacement(labelAnchor.x, labelAnchor.y, viewport) : null;
  const scrollDir = (action.direction ?? 'down').toLowerCase();

  return (
    <div
      className={[
        'action-item',
        `tone-${effectiveTone}`,
        `kind-${action.kind}`,
        `scroll-${scrollDir}`,
        pressed ? 'pressed' : '',
        holding ? 'holding' : '',
        busy ? 'busy' : '',
        shownResult ? 'result-visible' : '',
        fading ? 'fading' : '',
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <canvas ref={canvasRef} className="action-trail" aria-hidden="true" />

      {action.kind === 'approval' && action.bounds && (
        <div
          className="action-approval-box"
          style={rectStyle(action.bounds)}
          aria-hidden="true"
        />
      )}

      {action.kind === 'drag' && dragStart && dragEnd && (
        <svg
          className="action-drag-path"
          width={viewport.width}
          height={viewport.height}
          viewBox={`0 0 ${viewport.width} ${viewport.height}`}
          aria-hidden="true"
        >
          <line
            x1={dragStart.x}
            y1={dragStart.y}
            x2={dragEnd.x}
            y2={dragEnd.y}
          />
          <circle cx={dragStart.x} cy={dragStart.y} r={5} />
          <circle cx={dragEnd.x} cy={dragEnd.y} r={5} />
        </svg>
      )}

      {ripples.map((ripple, index) => (
        <span
          key={index}
          className="action-ripple"
          style={{
            left: ripple.x,
            top: ripple.y,
            width: ripple.size,
            height: ripple.size,
            marginLeft: -ripple.size / 2,
            marginTop: -ripple.size / 2,
            animationDelay: `${ripple.delay}ms`,
          }}
          aria-hidden="true"
        />
      ))}

      <div ref={haloRef} className="action-halo-anchor">
        <span className="action-halo" aria-hidden="true" />
        {badge && <span className="action-badge show">{badge}</span>}
      </div>

      {action.kind === 'scroll' && (
        <div
          className="action-scroll-widget"
          style={hudPlacement(action.x, action.y, viewport, 48, 78, 26)}
          aria-hidden="true"
        >
          <span className="action-wheel" />
          <span
            className="action-scroll-arrows"
            style={{ transform: `rotate(${scrollRotation(action.direction)}deg)` }}
          >
            <i />
            <i />
            <i />
          </span>
        </div>
      )}

      {action.kind === 'type' && (
        <div
          className="action-type-hud action-hud"
          style={hudPlacement(action.x, action.y, viewport, 310, 48)}
          aria-hidden="true"
        >
          <KeyboardIcon />
          <span className="action-type-label">{t('approvalAction.type')}</span>
          <span className="action-type-text">{visibleTyped}</span>
          <span className="action-type-caret" />
        </div>
      )}

      {action.kind === 'press' && (
        <div
          className="action-key-hud action-hud"
          style={hudPlacement(action.x, action.y, viewport, 240, 48)}
          aria-hidden="true"
        >
          <KeyboardIcon />
          <span className="action-key-row">
            {keys.map((key, index) => (
              <span key={`${key}-${index}`} className="action-key-unit">
                <kbd
                  className={`action-keycap${activeKey === index ? ' down' : ''}`}
                >
                  {formatKeycap(key)}
                </kbd>
                {index < keys.length - 1 && <span className="action-key-plus">+</span>}
              </span>
            ))}
          </span>
        </div>
      )}

      {label && (
        <div
          className={`action-label-anchor${label.flipLeft ? ' flip-left' : ''}`}
          style={{ left: label.left, top: label.top }}
        >
          <div
            className={`action-label${shownResult ? ' result' : ''}${
              shownResult ? ` tone-${resultToneName}` : ''
            }`}
          >
            {labelText}
          </div>
        </div>
      )}

      {shownResult && (
        <span
          className="action-result-mark"
          style={{ left: focus.x, top: focus.y }}
          aria-hidden="true"
        >
          <ResultGlyph outcome={shownResult.outcome} />
        </span>
      )}
    </div>
  );
}

function rectStyle(rect: OverlayRect): CSSProperties {
  return {
    left: rect.x,
    top: rect.y,
    width: rect.width,
    height: rect.height,
  };
}
