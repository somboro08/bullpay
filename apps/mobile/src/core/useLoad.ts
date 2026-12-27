import {useCallback, useEffect, useRef, useState} from 'react';

/** Chargement avec états vide/erreur et actualisation périodique facultative. */
export function useLoad<T>(load: () => Promise<T>, deps: unknown[] = [], everyMs = 0) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const latest = useRef(0);
  const fn = useRef(load);
  fn.current = load;

  const reload = useCallback(async (visible = true) => {
    const run = ++latest.current;
    if (visible) {
      setBusy(true);
    }
    try {
      const result = await fn.current();
      if (run === latest.current) {
        setData(result);
        setError('');
      }
    } catch (e) {
      if (run === latest.current) {
        setError((e as Error).message);
      }
    } finally {
      if (run === latest.current) {
        setBusy(false);
      }
    }
  }, []);

  useEffect(() => {
    reload(false);
    if (!everyMs) {
      return;
    }
    const timer = setInterval(() => reload(false), everyMs);
    return () => clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [reload, everyMs, ...deps]);

  return {data, error, busy, reload};
}
