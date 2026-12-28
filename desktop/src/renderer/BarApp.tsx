import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type {
  KeyboardEvent as ReactKeyboardEvent,
  PointerEvent as ReactPointerEvent,
} from 'react';
import type { BarAnchor, BarState, ConsoleSection } from '../shared/bar';
import type { HarnessChoice, HarnessStatus, LiveEvent, LiveState } from '../shared/rpc';
import type { Translate } from '../shared/i18n';
import {
  localizeErrorMessage,
  localizeLiveEventError,
  localizeSidecarMessage,
  localizeStatusMessage,
} from '../shared/i18n/errors';
import { isListeningToggleKey, listeningToggleLabel } from '../shared/shortcuts';
import { useI18n } from './i18n/I18nProvider';
import { LiveController } from './live/liveController';

type OrbVisualState =
  | 'idle'
  | 'listening'
  | 'thinking'
  | 'acting'
  | 'speaking'
  | 'approval'
  | 'error'
  | 'offline';

function OrbArrowIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M7.5 16.5 16.5 7.5M9.5 7.5h7v7" />
    </svg>
  );
}

function OrbActingIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M6.2 4.6 18.6 10.8l-5.3 1.6-2.2 5.2z" />
      <path d="M15.5 15.5c1.3.4 2.2 1.3 2.6 2.6" opacity="0.55" />
    </svg>
  );
}

function OrbAlertIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M12 7.2v6" />
      <circle cx="12" cy="16.6" r="1" fill="currentColor" stroke="none" />
    </svg>
  );
}

function OrbOfflineIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M5 5l14 14" />
      <path d="M8.5 8.5a5 5 0 0 0 0 7M15.5 8.5a5 5 0 0 1 0 7" />
    </svg>
  );
}

function OrbEqualizer({ speaking = false }: { speaking?: boolean }) {
  return (
    <span className={`orb-eq${speaking ? ' orb-eq-speaking' : ''}`} aria-hidden="true">
      <i />
      <i />
      <i />
      <i />
      <i />
    </span>
  );
}

function OrbOrbitDots() {
  return (
    <span className="orb-orbit" aria-hidden="true">
      <i />
      <i />
      <i />
    </span>
  );
}

function OrbGlyph({ state }: { state: OrbVisualState }) {
  switch (state) {
    case 'listening':
      return <OrbEqualizer />;
    case 'speaking':
      return <OrbEqualizer speaking />;
    case 'thinking':
      return <OrbOrbitDots />;
    case 'acting':
      return <OrbActingIcon />;
    case 'approval':
    case 'error':
      return <OrbAlertIcon />;
    case 'offline':
      return <OrbOfflineIcon />;
    default:
      return <OrbArrowIcon />;
  }
}

function MenuMicIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <rect x="9" y="3" width="6" height="12" rx="3" />
      <path d="M5 11a7 7 0 0 0 14 0M12 18v3" />
    </svg>
  );
}

function MenuHistoryIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M4 12a8 8 0 1 0 2.3-5.6L4 8.6" />
      <path d="M4 4v4.6h4.6M12 8v4.4l3 1.8" />
    </svg>
  );
}

function MenuSettingsIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <circle cx="12" cy="12" r="3" />
      <path d="M19 12a7 7 0 0 0-.1-1.1l2-1.5-2-3.5-2.4 1a7 7 0 0 0-1.9-1.1L14.2 3h-4.4l-.4 2.8a7 7 0 0 0-1.9 1.1l-2.4-1-2 3.5 2 1.5a7 7 0 0 0 0 2.2l-2 1.5 2 3.5 2.4-1a7 7 0 0 0 1.9 1.1l.4 2.8h4.4l.4-2.8a7 7 0 0 0 1.9-1.1l2.4 1 2-3.5-2-1.5c.1-.3.1-.7.1-1.1Z" />
    </svg>
  );
}

function MenuQuitIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path d="M10 4H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h4M15 16l4-4-4-4M19 12H9" />
    </svg>
  );
}

function liveStateLabel(state: LiveState, t: Translate): string {
  switch (state) {
    case 'connecting':
      return t('live.state.connecting');
    case 'ready':
      return t('live.state.ready');
    case 'thinking':
      return t('live.state.thinking');
    case 'acting':
      return t('live.state.acting');
    case 'transcribing':
      return t('live.state.transcribing');
    case 'speaking':
      return t('live.state.speaking');
    case 'closing':
      return t('live.state.closing');
    default:
      return t('live.state.listening');
  }
}

export default function BarApp() {
  const { locale, t } = useI18n();
  const [barState, setBarState] = useState<BarState | null>(null);
  const [liveState, setLiveState] = useState<LiveState>('idle');
  const [liveTranscript, setLiveTranscript] = useState('');
  const [liveReply, setLiveReply] = useState('');
  const [liveToolStatus, setLiveToolStatus] = useState<string | null>(null);
  const [liveApproval, setLiveApproval] = useState<{
    requestId: string;
    callId?: string;
    name: string;
    input?: unknown;
    reason?: string;
  } | null>(null);
  const [harnessChoice, setHarnessChoice] = useState<HarnessChoice | null>(null);
  const [harnessPrompt, setHarnessPrompt] = useState('');
  const [harnessFrameUrl, setHarnessFrameUrl] = useState<string | null>(null);
  const [harnessStatus, setHarnessStatus] = useState<HarnessStatus | null>(null);
  const [harnessWorkspace, setHarnessWorkspace] = useState('');
  const [harnessId, setHarnessId] = useState('');
  const [harnessBusy, setHarnessBusy] = useState(false);
  const [localError, setLocalError] = useState<string | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const [hovered, setHovered] = useState(false);
  const [pressed, setPressed] = useState(false);

  const liveRef = useRef<LiveController | null>(null);
  const liveStateRef = useRef<LiveState>('idle');
  const menuOpenRef = useRef(false);
  const focusMenuFirstRef = useRef(false);
  const toggleListeningRef = useRef<() => void>(() => undefined);
  const lastToggleAtRef = useRef(0);
  const toggleInFlightRef = useRef(false);
  const liveInputRef = useRef('');
  const stageRef = useRef<HTMLDivElement | null>(null);
  const orbRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const dragRef = useRef<{
    id: number;
    startX: number;
    startY: number;
    started: boolean;
    dragging: boolean;
  } | null>(null);
  const suppressClickRef = useRef(false);
  const tRef = useRef(t);
  const localeRef = useRef(locale);
  tRef.current = t;
  localeRef.current = locale;

  const liveActive = liveState !== 'idle' && liveState !== 'closed';
  liveStateRef.current = liveState;
  menuOpenRef.current = menuOpen;

  useEffect(() => {
    const controller = new LiveController({
      onState: (next) => {
        setLiveState(next);
        if (next === 'listening') {
          setLocalError(null);
          setLiveTranscript('');
          setLiveReply('');
        }
        if (next === 'idle' || next === 'closed') {
          liveInputRef.current = '';
          setLiveApproval(null);
        }
        if (next === 'closed') {
          setHarnessChoice(null);
          setHarnessPrompt('');
          setHarnessBusy(false);
        }
      },
      onEvent: (event) => handleLiveEvent(event),
      onError: (message) => setLocalError(message),
      translate: (key, params) => tRef.current(key, params),
      localizeError: (error) => localizeErrorMessage(error, localeRef.current),
      formatLiveError: (code, message) =>
        localizeLiveEventError(code, message, localeRef.current),
    });
    liveRef.current = controller;

    const offState = window.diveBar.onState((next) => setBarState(next));
    const offFocus = window.diveBar.onFocusInput(() => {
      orbRef.current?.focus();
    });
    const offToggle = window.diveBar.onToggleListening(() => toggleListeningRef.current());
    const offLive = window.dive.onLiveEvent((event) => controller.handleEvent(event));
    void window.diveBar
      .getState()
      .then((initial) => setBarState(initial))
      .catch(() => undefined);

    return () => {
      offState();
      offFocus();
      offToggle();
      offLive();
      controller.dispose();
      if (liveRef.current === controller) {
        liveRef.current = null;
      }
    };
  }, []);

  useLayoutEffect(() => {
    const element = stageRef.current;
    if (!element) {
      return;
    }
    const report = () => {
      const width = Math.ceil(element.offsetWidth);
      const height = Math.ceil(element.offsetHeight);
      if (width > 0 && height > 0) {
        window.diveBar.resize(width, height);
      }
    };
    report();
    const observer = new ResizeObserver(report);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    const element = stageRef.current;
    if (!element) {
      return;
    }
    const width = Math.ceil(element.offsetWidth);
    const height = Math.ceil(element.offsetHeight);
    if (width > 0 && height > 0) {
      window.diveBar.resize(width, height);
    }
  }, [barState?.anchor]);

  useEffect(() => {
    if (!menuOpen) {
      return;
    }
    const closeOnBlur = () => setMenuOpen(false);
    const closeOnPointerDown = (event: PointerEvent) => {
      const target = event.target;
      if (target instanceof Element && (target.closest('.orb-menu') || target.closest('.orb'))) {
        return;
      }
      setMenuOpen(false);
    };
    window.addEventListener('blur', closeOnBlur);
    window.addEventListener('pointerdown', closeOnPointerDown, true);
    return () => {
      window.removeEventListener('blur', closeOnBlur);
      window.removeEventListener('pointerdown', closeOnPointerDown, true);
    };
  }, [menuOpen]);

  useEffect(() => {
    if (!menuOpen || !focusMenuFirstRef.current) {
      return;
    }
    focusMenuFirstRef.current = false;
    menuRef.current
      ?.querySelector<HTMLButtonElement>('.orb-menu-item')
      ?.focus({ preventScroll: true });
  }, [menuOpen]);

  useEffect(() => {
    const path = harnessChoice?.visualContext?.framePath;
    setHarnessFrameUrl(null);
    if (!path) {
      return;
    }
    let cancelled = false;
    void window.dive
      .getFrameDataUrl(path)
      .then((url) => {
        if (!cancelled) {
          setHarnessFrameUrl(url);
        }
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [harnessChoice?.pendingId, harnessChoice?.visualContext?.framePath]);

  async function ensureSession(): Promise<boolean> {
    if (!barState?.sidecarAlive) {
      setLocalError(tRef.current('bar.error.runtimeOffline'));
      return false;
    }
    if (liveStateRef.current !== 'idle' && liveStateRef.current !== 'closed') {
      return true;
    }
    setLocalError(null);
    setLiveTranscript('');
    setLiveReply('');
    setLiveToolStatus(null);
    setLiveApproval(null);
    liveInputRef.current = '';
    const controller = liveRef.current;
    if (!controller) {
      return false;
    }
    try {
      const snapshot = await window.dive.getSettings();
      const inputDeviceId = snapshot.settings.liveInputDeviceId || undefined;
      if (snapshot.settings.voiceMode === 'realtime') {
        const provider = snapshot.settings.liveProvider.trim();
        if (!provider) {
          setLocalError(tRef.current('bar.error.noProvider'));
          return false;
        }
        await controller.start(
          {
            provider,
            model: snapshot.settings.liveModel || undefined,
            region: snapshot.settings.liveRegion || undefined,
            workspaceId: snapshot.settings.liveWorkspaceId || undefined,
            outputAudio: snapshot.settings.liveSpeakReplies !== false,
            video: {
              enabled: snapshot.settings.liveVideoEnabled,
              fps: snapshot.settings.liveFps,
            },
          },
          { captureAudio: true, inputDeviceId },
        );
        return Boolean(controller.activeSessionId);
      }
      const agentProvider = snapshot.settings.agentProvider;
      const agentModel =
        agentProvider === 'deepseek'
          ? snapshot.settings.deepseekModel
          : agentProvider === 'qwen'
            ? snapshot.settings.qwenModel
            : agentProvider === 'claude'
              ? snapshot.settings.claudeModel
              : snapshot.settings.plannerModel;
      await controller.startAgent(
        { planner: agentProvider, model: agentModel || undefined },
        { inputDeviceId },
      );
      return Boolean(controller.activeSessionId);
    } catch (error) {
      setLocalError(localizeErrorMessage(error, localeRef.current));
      return false;
    }
  }

  async function stopLive(): Promise<void> {
    setLocalError(null);
    setLiveToolStatus(null);
    setLiveApproval(null);
    await liveRef.current?.stop();
  }

  async function interruptLive(): Promise<void> {
    await liveRef.current?.interrupt();
  }

  async function resolveHarnessChoice(
    action: 'confirm' | 'select' | 'cancel',
    extra: { workspaceId?: string; harness?: string; prompt?: string } = {},
  ): Promise<void> {
    if (!harnessChoice || harnessBusy) return;
    const pendingId = harnessChoice.pendingId;
    if (!pendingId) {
      setHarnessChoice(null);
      return;
    }
    setHarnessBusy(true);
    try {
      const prompt = action === 'cancel' ? '' : (extra.prompt ?? harnessPrompt).trim();
      const result = await window.dive.resolveHarnessChoice({
        pendingId,
        action,
        ...(extra.workspaceId ? { workspaceId: extra.workspaceId } : {}),
        ...(extra.harness ? { harness: extra.harness } : {}),
        ...(prompt ? { prompt } : {}),
      });
      setHarnessBusy(false);
      if (result.status !== 'needs_choice') {
        setHarnessChoice(null);
        setHarnessPrompt('');
      }
    } catch (error) {
      setHarnessBusy(false);
      setLocalError(localizeErrorMessage(error, localeRef.current));
    }
  }

  async function chooseHarnessFolder(): Promise<void> {
    if (!harnessChoice || harnessBusy) return;
    const pendingId = harnessChoice.pendingId;
    if (!pendingId) {
      setHarnessChoice(null);
      return;
    }
    setHarnessBusy(true);
    try {
      const picked = await window.dive.chooseFolder();
      if (picked.canceled || !picked.path) {
        setHarnessBusy(false);
        return;
      }
      const prompt = harnessPrompt.trim();
      const result = await window.dive.resolveHarnessChoice({
        pendingId,
        action: 'select_folder',
        path: picked.path,
        ...(prompt ? { prompt } : {}),
      });
      setHarnessBusy(false);
      if (result.status !== 'needs_choice') {
        setHarnessChoice(null);
        setHarnessPrompt('');
      }
    } catch (error) {
      setHarnessBusy(false);
      setLocalError(localizeErrorMessage(error, localeRef.current));
    }
  }

  async function toggleListening(): Promise<void> {
    const now = Date.now();
    if (now - lastToggleAtRef.current < 250) {
      return;
    }
    lastToggleAtRef.current = now;
    if (toggleInFlightRef.current) {
      return;
    }
    toggleInFlightRef.current = true;
    try {
      const controller = liveRef.current;
      if (!controller) {
        return;
      }
      const state = liveStateRef.current;
      if (state === 'idle' || state === 'closed') {
        if (await ensureSession() && controller.isAgentMode) {
          await controller.startRecording();
        }
        return;
      }
      if (!controller.isAgentMode) {
        await stopLive();
        return;
      }
      if (controller.isRecording) {
        await controller.stopRecordingAndCommit();
        return;
      }
      if (liveApproval) {
        await controller.startRecording();
        return;
      }
      if (state === 'ready' || state === 'listening') {
        await controller.startRecording();
        return;
      }
      await controller.interrupt();
    } finally {
      toggleInFlightRef.current = false;
    }
  }

  toggleListeningRef.current = () => {
    void toggleListening();
  };

  function handleLiveEvent(event: LiveEvent): void {
    const translate = tRef.current;
    if (event.type === 'input_transcript') {
      const chunk = event.text || event.delta || '';
      if (event.final) {
        setLiveTranscript(chunk || liveInputRef.current);
        liveInputRef.current = '';
      } else if (chunk) {
        liveInputRef.current = event.delta && !event.text ? liveInputRef.current + chunk : chunk;
        setLiveTranscript(liveInputRef.current);
      }
      return;
    }
    if (event.type === 'output_text') {
      if (event.delta) {
        setLiveReply((previous) => previous + event.delta);
      }
      if (event.final && event.text) {
        setLiveReply(event.text);
      }
      return;
    }
    if (event.type === 'approval_request' && event.requestId) {
      const name = event.name || translate('bar.approval.actionFallback');
      setLiveApproval({
        requestId: event.requestId,
        callId: event.callId,
        name,
        input: event.input,
        reason: event.reason
          ? localizeSidecarMessage(event.reason, localeRef.current)
          : undefined,
      });
      setLiveToolStatus(translate('bar.tool.approvalNeeded', { name }));
      return;
    }
    if (event.type === 'tool_call') {
      setLiveToolStatus(
        translate('bar.tool.running', {
          name: event.name || translate('bar.tool.fallback'),
        }),
      );
      return;
    }
    if (event.type === 'tool_result') {
      setLiveApproval((current) =>
        !current || !event.callId || current.callId === event.callId ? null : current,
      );
      if (event.status === 'cancelled') {
        const takeover = (event.error ?? '').toLowerCase().includes('user took over');
        setLiveToolStatus(takeover ? translate('bar.tool.takeover') : null);
      } else {
        setLiveToolStatus(
          translate(event.ok ? 'bar.tool.done' : 'bar.tool.failed', {
            name: event.name || translate('bar.tool.fallbackTitle'),
          }),
        );
      }
      return;
    }
    if (event.type === 'turn_end') {
      setLiveToolStatus(null);
      setLiveTranscript('');
      return;
    }
    if (event.type === 'harness_choice' && event.harnessChoice) {
      const choice = event.harnessChoice;
      if (choice.status === 'pending' || choice.status === 'needs_folder') {
        setHarnessChoice(choice);
        setHarnessPrompt(choice.finalPrompt ?? '');
        setHarnessBusy(false);
        setHarnessWorkspace((previous) => {
          const ids = (choice.workspaces ?? []).map((workspace) => workspace.id);
          if (previous && ids.includes(previous)) return previous;
          return choice.defaultWorkspaceId || ids[0] || '';
        });
        setHarnessId((previous) => {
          const ids = (choice.harnesses ?? []).filter((item) => item.available).map((item) => item.id);
          if (previous && ids.includes(previous)) return previous;
          return choice.defaultHarness || ids[0] || '';
        });
      } else {
        setHarnessChoice(null);
        setHarnessPrompt('');
        setHarnessBusy(false);
        if (choice.status === 'error' && choice.message) {
          setLocalError(localizeSidecarMessage(choice.message, localeRef.current));
        }
      }
      return;
    }
    if (event.type === 'harness_status' && event.harnessStatus) {
      setHarnessStatus(event.harnessStatus);
      return;
    }
    if (event.type === 'closed') {
      setLiveApproval(null);
      setLiveToolStatus(null);
      setLiveTranscript('');
      setLiveReply('');
      setHarnessChoice(null);
      setHarnessPrompt('');
      setHarnessBusy(false);
      return;
    }
    if (event.type === 'error') {
      setLocalError(
        localizeLiveEventError(event.code, event.message || event.error, localeRef.current),
      );
    }
  }

  function openConsole(section: ConsoleSection) {
    setMenuOpen(false);
    window.diveBar.openConsole(section);
  }

  function handleKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (harnessChoice && event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      void resolveHarnessChoice('cancel');
      return;
    }
    if (isListeningToggleKey(event)) {
      event.preventDefault();
      event.stopPropagation();
      void toggleListening();
      return;
    }
    if (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10')) {
      event.preventDefault();
      event.stopPropagation();
      setHovered(false);
      setPressed(false);
      focusMenuFirstRef.current = true;
      setMenuOpen(true);
      return;
    }
    if (menuOpenRef.current && menuRef.current) {
      const items = Array.from(
        menuRef.current.querySelectorAll<HTMLButtonElement>('.orb-menu-item'),
      );
      if (items.length > 0) {
        const current = items.indexOf(document.activeElement as HTMLButtonElement);
        if (event.key === 'ArrowDown') {
          event.preventDefault();
          items[(current + 1 + items.length) % items.length].focus({ preventScroll: true });
          return;
        }
        if (event.key === 'ArrowUp') {
          event.preventDefault();
          items[(current - 1 + items.length) % items.length].focus({ preventScroll: true });
          return;
        }
        if (event.key === 'Home') {
          event.preventDefault();
          items[0].focus({ preventScroll: true });
          return;
        }
        if (event.key === 'End') {
          event.preventDefault();
          items[items.length - 1].focus({ preventScroll: true });
          return;
        }
      }
    }
    if (event.key !== 'Escape') {
      return;
    }
    event.preventDefault();
    if (menuOpenRef.current) {
      setMenuOpen(false);
      orbRef.current?.focus({ preventScroll: true });
      return;
    }
    if (liveActive) {
      void stopLive();
    }
  }

  function handleOrbPointerDown(event: ReactPointerEvent<HTMLButtonElement>) {
    if (event.button !== 0) {
      return;
    }
    dragRef.current = {
      id: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      started: false,
      dragging: false,
    };
    setPressed(true);
    event.currentTarget.setPointerCapture(event.pointerId);
  }

  function handleOrbPointerMove(event: ReactPointerEvent<HTMLButtonElement>) {
    const drag = dragRef.current;
    if (!drag || drag.id !== event.pointerId || drag.started) {
      return;
    }
    if (Math.hypot(event.clientX - drag.startX, event.clientY - drag.startY) <= 4) {
      return;
    }
    drag.started = true;
    drag.dragging = true;
    setMenuOpen(false);
    setHovered(false);
    window.diveBar.dragStart(drag.startX, drag.startY);
  }

  function finishOrbPointer(event: ReactPointerEvent<HTMLButtonElement>) {
    setPressed(false);
    const drag = dragRef.current;
    if (!drag || drag.id !== event.pointerId) {
      return;
    }
    dragRef.current = null;
    try {
      event.currentTarget.releasePointerCapture(event.pointerId);
    } catch {
      // capture may already be released
    }
    if (drag.dragging) {
      window.diveBar.dragEnd();
    }
    if (drag.started || drag.dragging) {
      suppressClickRef.current = true;
      window.setTimeout(() => {
        suppressClickRef.current = false;
      }, 120);
    }
  }

  function handleOrbClick() {
    if (suppressClickRef.current) {
      suppressClickRef.current = false;
      return;
    }
    if (menuOpenRef.current) {
      setMenuOpen(false);
      return;
    }
    const controller = liveRef.current;
    if (!controller) {
      return;
    }
    if (liveApproval) {
      if (controller.isAgentMode) {
        void (controller.isRecording
          ? controller.stopRecordingAndCommit()
          : controller.startRecording());
      }
      return;
    }
    if (!liveActive) {
      void (async () => {
        if (await ensureSession() && controller.isAgentMode) {
          await controller.startRecording();
        }
      })();
      return;
    }
    if (controller.isAgentMode) {
      if (controller.isRecording || liveState === 'listening') {
        void controller.stopRecordingAndCommit();
        return;
      }
      if (liveState === 'ready') {
        void controller.startRecording();
        return;
      }
      if (
        liveState === 'thinking' ||
        liveState === 'acting' ||
        liveState === 'speaking' ||
        liveState === 'transcribing'
      ) {
        void interruptLive();
        return;
      }
      void stopLive();
      return;
    }
    if (liveState === 'listening' || liveState === 'ready') {
      void stopLive();
      return;
    }
    if (
      liveState === 'thinking' ||
      liveState === 'acting' ||
      liveState === 'speaking' ||
      liveState === 'transcribing'
    ) {
      void interruptLive();
      return;
    }
    void stopLive();
  }

  const anchor: BarAnchor = barState?.anchor ?? 'bottom-right';
  const toggleShortcut = listeningToggleLabel(window.dive.platform);
  const offline = barState !== null && !barState.sidecarAlive;

  let visualState: OrbVisualState = 'idle';
  if (offline) {
    visualState = 'offline';
  } else if (liveApproval) {
    visualState = 'approval';
  } else if (harnessChoice) {
    visualState = 'approval';
  } else if (liveActive) {
    if (liveState === 'listening') {
      visualState = 'listening';
    } else if (liveState === 'ready') {
      visualState = 'idle';
    } else if (liveState === 'speaking') {
      visualState = 'speaking';
    } else if (liveState === 'acting') {
      visualState = 'acting';
    } else {
      visualState = 'thinking';
    }
  } else if (localError) {
    visualState = 'error';
  }

  let showCaption = false;
  let captionTitle = '';
  let captionText = '';
  let captionSub = '';
  let captionDots = false;
  let captionWave = false;
  let captionPlain = false;

  if (offline) {
    showCaption = true;
    captionTitle = t('bar.orb.state.offline');
    captionText = barState?.sidecarMessage
      ? localizeStatusMessage(barState.sidecarMessage, locale)
      : '';
    captionSub = t('bar.orb.offlineHint');
  } else if (liveApproval) {
    showCaption = true;
    captionTitle = t('bar.orb.state.approval');
    captionText =
      liveApproval.reason || t('bar.approval.title', { name: liveApproval.name });
    captionSub = t(
      liveRef.current?.isAgentMode === false
        ? 'bar.approval.voiceHint'
        : 'bar.approval.voiceHintPress',
    );
  } else if (liveActive) {
    showCaption = true;
    if (liveState === 'speaking') {
      captionTitle = t('bar.role.dive');
      captionPlain = true;
      captionWave = true;
      captionText = liveReply || t('bar.orb.hint.speaking');
    } else if (liveState === 'acting') {
      captionTitle = t('bar.caption.acting');
      captionText = liveToolStatus || t('bar.orb.hint.acting');
    } else if (liveState === 'thinking') {
      captionTitle = t('bar.caption.thinking');
      captionDots = true;
      captionText = liveToolStatus || liveTranscript || t('bar.orb.hint.thinking');
    } else if (liveState === 'listening') {
      captionTitle = t('bar.caption.listening');
      captionDots = true;
      captionWave = true;
      captionText = liveTranscript || t('bar.orb.hint.listening');
    } else if (liveState === 'ready') {
      captionTitle = t('bar.caption.ready');
      captionText =
        liveReply ||
        liveTranscript ||
        t(liveRef.current?.isAgentMode === false ? 'bar.orb.hint.realtimeReady' : 'bar.orb.hint.ready');
    } else {
      captionTitle = liveStateLabel(liveState, t);
      captionText = liveTranscript || liveToolStatus || '';
    }
  } else if (localError) {
    showCaption = true;
    captionTitle = t('bar.orb.state.error');
    captionText = localError;
  }

  const menuToggleLabel = liveActive ? t('bar.menu.stop') : t('bar.menu.start');
  const harnessBoundLabel =
    harnessStatus?.workspaceName && harnessStatus.harnessLabel
      ? `${harnessStatus.workspaceName} · ${harnessStatus.harnessLabel}`
      : '';
  const selectedWorkspace = (harnessChoice?.workspaces ?? []).find(
    (workspace) => workspace.id === harnessWorkspace,
  );
  const selectedHarness = (harnessChoice?.harnesses ?? []).find(
    (item) => item.id === harnessId,
  );
  const harnessAgentLabel = selectedHarness?.label || t('bar.harness.agentFallback');
  const handoffTarget = [selectedHarness?.label, selectedWorkspace?.name]
    .filter(Boolean)
    .join(' · ');
  const visualContext = harnessChoice?.visualContext;
  const visualWindowTitle =
    visualContext?.windowTitle?.trim() || visualContext?.processName?.trim() || '';
  const visualProcess = visualContext?.processName?.trim() || '';
  const visualWindowLabel =
    visualProcess &&
    visualWindowTitle &&
    !visualWindowTitle.toLowerCase().includes(visualProcess.toLowerCase())
      ? `${visualWindowTitle} · ${visualProcess}`
      : visualWindowTitle;
  const visualElements = visualContext?.elements ?? [];
  const hasVisualContext = Boolean(
    visualWindowLabel || visualElements.length > 0 || visualContext?.framePath || visualContext?.frameId,
  );
  const canConfirmHarness =
    Boolean(harnessWorkspace && harnessId && harnessPrompt.trim()) && !harnessBusy;
  const showTooltip = hovered && !showCaption && !menuOpen && !harnessChoice;

  useEffect(() => {
    window.diveBar.setTooltipVisible(showTooltip);
  }, [showTooltip]);

  useEffect(() => {
    return () => {
      window.diveBar.setTooltipVisible(false);
    };
  }, []);

  return (
    <div
      ref={stageRef}
      className={[
        'orb-stage',
        `anchor-${anchor}`,
        menuOpen ? 'menu-open' : '',
        showCaption ? 'has-caption' : '',
      ]
        .filter(Boolean)
        .join(' ')}
      data-state={visualState}
      onKeyDown={handleKeyDown}
    >
      {menuOpen ? (
        <div ref={menuRef} className="orb-menu" role="menu" aria-label={t('bar.menu.aria')}>
          <button
            type="button"
            className="orb-menu-item"
            role="menuitem"
            onClick={() => {
              setMenuOpen(false);
              if (liveActive) {
                void stopLive();
              } else {
                void toggleListening();
              }
            }}
          >
            <MenuMicIcon />
            <span>{menuToggleLabel}</span>
            <span className="orb-menu-kbd">{toggleShortcut}</span>
          </button>
          <button
            type="button"
            className="orb-menu-item"
            role="menuitem"
            onClick={() => openConsole('history')}
          >
            <MenuHistoryIcon />
            <span>{t('bar.button.history')}</span>
          </button>
          <button
            type="button"
            className="orb-menu-item"
            role="menuitem"
            onClick={() => openConsole('settings')}
          >
            <MenuSettingsIcon />
            <span>{t('bar.button.settings')}</span>
          </button>
          <div className="orb-menu-sep" role="separator" />
          <button
            type="button"
            className="orb-menu-item danger"
            role="menuitem"
            onClick={() => {
              setMenuOpen(false);
              window.diveBar.quit();
            }}
          >
            <MenuQuitIcon />
            <span>{t('bar.menu.quit')}</span>
          </button>
        </div>
      ) : harnessChoice && !offline ? (
        <div
          className="orb-harness-choice"
          role="dialog"
          aria-live="polite"
          aria-label={t('bar.harness.choiceAria')}
        >
          <div className="orb-handoff-head">
            <span className="orb-handoff-icon" aria-hidden="true">
              !
            </span>
            <div className="orb-handoff-heading">
              <div className="orb-handoff-title">
                {harnessChoice.status === 'needs_folder'
                  ? t('bar.harness.chooseFolder')
                  : t('bar.harness.confirmTitle')}
              </div>
              <div className="orb-handoff-sub">
                {harnessChoice.question ||
                  (harnessChoice.status === 'needs_folder'
                    ? t('bar.harness.noFolder')
                    : t('bar.harness.confirmSub'))}
              </div>
            </div>
            {handoffTarget && <span className="orb-handoff-target">→ {handoffTarget}</span>}
          </div>

          {harnessChoice.originalText && (
            <div className="orb-handoff-section">
              <span className="orb-handoff-label">{t('bar.harness.youSaid')}</span>
              <div className="orb-handoff-quote">“{harnessChoice.originalText}”</div>
            </div>
          )}

          <div className="orb-handoff-section">
            <div className="orb-handoff-label-row">
              <span className="orb-handoff-label">
                {t('bar.harness.finalPrompt', { harness: harnessAgentLabel })}
              </span>
              <span className="orb-handoff-edit-hint">{t('bar.harness.promptEditable')}</span>
            </div>
            <textarea
              className="orb-handoff-prompt"
              value={harnessPrompt}
              onChange={(event) => setHarnessPrompt(event.target.value)}
              disabled={harnessBusy}
              spellCheck={false}
              aria-label={t('bar.harness.finalPrompt', { harness: harnessAgentLabel })}
            />
          </div>

          <div className="orb-handoff-section">
            <span className="orb-handoff-label">{t('bar.harness.visualContext')}</span>
            {harnessFrameUrl && (
              <img
                className="orb-handoff-thumb"
                src={harnessFrameUrl}
                alt={t('bar.harness.screenshotAlt')}
              />
            )}
            {hasVisualContext ? (
              <div className="orb-handoff-chips">
                {visualWindowLabel && (
                  <span className="orb-handoff-chip" title={visualWindowLabel}>
                    <i>▣</i>
                    {visualWindowLabel}
                  </span>
                )}
                {visualElements.slice(0, 8).map((element, index) => (
                  <span
                    key={`${element.id || element.name || 'element'}-${index}`}
                    className="orb-handoff-chip"
                    title={element.role ? `${element.name || ''} · ${element.role}` : element.name}
                  >
                    <i>◈</i>
                    {element.name || element.role}
                  </span>
                ))}
              </div>
            ) : (
              <div className="orb-handoff-empty">{t('bar.harness.noVisualContext')}</div>
            )}
          </div>

          <div className="orb-handoff-section">
            <span className="orb-handoff-label">{t('bar.harness.target')}</span>
            {(harnessChoice.workspaces ?? []).length > 0 ? (
              <div className="orb-harness-group">
                <span className="orb-harness-label">{t('bar.harness.project')}</span>
                <div className="orb-harness-options">
                  {(harnessChoice.workspaces ?? []).map((workspace) => (
                    <button
                      key={workspace.id}
                      type="button"
                      className={`orb-harness-option${harnessWorkspace === workspace.id ? ' selected' : ''}`}
                      aria-pressed={harnessWorkspace === workspace.id}
                      disabled={harnessBusy}
                      onClick={() => setHarnessWorkspace(workspace.id)}
                    >
                      {workspace.name}
                    </button>
                  ))}
                </div>
              </div>
            ) : (
              <div className="orb-handoff-empty">{t('bar.harness.noFolder')}</div>
            )}
            {(harnessChoice.harnesses ?? []).some((item) => item.available) && (
              <div className="orb-harness-group orb-handoff-group-spaced">
                <span className="orb-harness-label">{t('bar.harness.harness')}</span>
                <div className="orb-harness-options">
                  {(harnessChoice.harnesses ?? [])
                    .filter((item) => item.available)
                    .map((item) => (
                      <button
                        key={item.id}
                        type="button"
                        className={`orb-harness-option${harnessId === item.id ? ' selected' : ''}`}
                        aria-pressed={harnessId === item.id}
                        disabled={harnessBusy}
                        onClick={() => setHarnessId(item.id)}
                      >
                        {item.label}
                      </button>
                    ))}
                </div>
              </div>
            )}
          </div>

          <div className="orb-handoff-voice" role="status">
            <span className="orb-handoff-voice-ico" aria-hidden="true">
              <MenuMicIcon />
            </span>
            <span className="orb-handoff-voice-copy">
              <b>{t('bar.harness.voiceWaiting')}</b>
              <small>{t('bar.harness.voiceHint')}</small>
            </span>
          </div>

          <div className="orb-harness-actions">
            <button
              type="button"
              className="orb-harness-button"
              disabled={harnessBusy}
              onClick={() => void resolveHarnessChoice('cancel')}
            >
              {t('bar.harness.cancel')}
            </button>
            <button
              type="button"
              className="orb-harness-button"
              disabled={harnessBusy}
              onClick={() => void chooseHarnessFolder()}
            >
              {t('bar.harness.chooseFolderButton')}
            </button>
            <button
              type="button"
              className="orb-harness-button primary"
              disabled={!canConfirmHarness}
              onClick={() =>
                void resolveHarnessChoice('select', {
                  workspaceId: harnessWorkspace,
                  harness: harnessId,
                  prompt: harnessPrompt,
                })
              }
            >
              {harnessBusy ? t('bar.harness.sending') : t('bar.harness.confirmSend')}
            </button>
          </div>
        </div>
      ) : showCaption ? (
        <div className="orb-caption" role="status" aria-live="polite">
          <div className="orb-cap-head">
            <span className="orb-cap-dot" />
            <span className={`orb-cap-title${captionPlain ? ' plain' : ''}`}>
              {captionTitle}
            </span>
            {captionDots && (
              <span className="orb-cap-dots" aria-hidden="true">
                <i />
                <i />
                <i />
              </span>
            )}
            {captionWave && (
              <span className="orb-cap-wave" aria-hidden="true">
                <i />
                <i />
                <i />
                <i />
              </span>
            )}
          </div>
          {captionText && <div className="orb-cap-text">{captionText}</div>}
          {captionSub && <div className="orb-cap-sub">{captionSub}</div>}
        </div>
      ) : null}

      {!menuOpen && !harnessChoice && !offline && harnessBoundLabel && (
        <div className="orb-harness-chip" role="status">
          {harnessBoundLabel}
        </div>
      )}

      <button
        ref={orbRef}
        type="button"
        className={`orb${pressed ? ' pressed' : ''}`}
        aria-label={t('bar.orb.aria')}
        onPointerEnter={() => setHovered(true)}
        onPointerLeave={() => setHovered(false)}
        onPointerDown={handleOrbPointerDown}
        onPointerMove={handleOrbPointerMove}
        onPointerUp={finishOrbPointer}
        onPointerCancel={finishOrbPointer}
        onLostPointerCapture={finishOrbPointer}
        onClick={handleOrbClick}
        onContextMenu={(event) => {
          event.preventDefault();
          event.stopPropagation();
          setHovered(false);
          setPressed(false);
          focusMenuFirstRef.current = false;
          setMenuOpen((open) => !open);
        }}
      >
        <span className="orb-ring r1" aria-hidden="true" />
        <span className="orb-ring r2" aria-hidden="true" />
        <span className="orb-body">
          <span className="orb-mark">
            <OrbGlyph state={visualState} />
          </span>
        </span>
        {(visualState === 'approval' || harnessChoice) && (
          <span className="orb-badge" aria-hidden="true">
            1
          </span>
        )}
      </button>
    </div>
  );
}
