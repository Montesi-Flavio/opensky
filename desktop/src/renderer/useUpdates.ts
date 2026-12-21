import { useCallback, useEffect, useState } from 'react';
import type { UpdateState } from '../shared/updates';

const DISABLED: UpdateState = {
  status: 'disabled',
  autoCheck: true,
  supported: false,
  currentVersion: '',
  checkedAt: null,
};

/** Main-process update state streamed over the desktop IPC bridge. */
export function useUpdates(): {
  state: UpdateState | null;
  check: () => void;
  download: () => void;
  install: () => void;
  setAutoCheck: (enabled: boolean) => void;
} {
  const [state, setState] = useState<UpdateState | null>(null);

  useEffect(() => {
    let cancelled = false;
    const api = window.dive?.updates;
    if (!api) {
      setState(DISABLED);
      return;
    }
    api
      .state()
      .then((next) => {
        if (!cancelled && next !== null) setState(next);
      })
      .catch(() => undefined);
    const unsubscribe = api.onState((next) => {
      if (!cancelled) setState(next);
    });
    return () => {
      cancelled = true;
      unsubscribe();
    };
  }, []);

  const check = useCallback(() => {
    void window.dive?.updates
      .check()
      .then((next) => {
        if (next !== null) setState(next);
      })
      .catch((error: unknown) => {
        setState((current) =>
          current === null
            ? current
            : {
                ...current,
                status: 'error',
                message: error instanceof Error ? error.message : String(error),
              },
        );
      });
  }, []);

  const download = useCallback(() => {
    void window.dive?.updates
      .download()
      .then((next) => {
        if (next !== null) setState(next);
      })
      .catch(() => undefined);
  }, []);

  const install = useCallback(() => {
    void window.dive?.updates.install().catch(() => undefined);
  }, []);

  const setAutoCheck = useCallback((enabled: boolean) => {
    setState((current) => (current === null ? current : { ...current, autoCheck: enabled }));
    void window.dive?.updates
      .setAutoCheck(enabled)
      .then((next) => {
        if (next !== null) setState(next);
      })
      .catch(() => undefined);
  }, []);

  return { state, check, download, install, setAutoCheck };
}
