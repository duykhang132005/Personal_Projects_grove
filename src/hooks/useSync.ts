import { useEffect, useRef, useState, type RefObject } from 'react';
import type { GroveData } from '../types';
import { API_URL, SYNC_ENABLED } from '../data/config';
import { onSignIn, requestSilentToken, validToken } from '../data/google';
import type { Account } from '../data/session';
import { SyncEngine, type SyncStatus } from '../data/sync';

/**
 * Runs the sync engine for a signed-in account: on load, shortly after
 * edits, on focus and when the browser comes back online. Demo mode
 * (account null) never starts it.
 */
export function useSync(
  account: Account | null,
  storageKey: string,
  dataRef: RefObject<GroveData>,
  applyRemote: (data: GroveData) => void
): { status: SyncStatus | null; engine: RefObject<SyncEngine | null> } {
  const engine = useRef<SyncEngine | null>(null);
  const [status, setStatus] = useState<SyncStatus | null>(null);
  const applyRef = useRef(applyRemote);
  useEffect(() => {
    applyRef.current = applyRemote;
  }, [applyRemote]);
  const sub = account?.sub ?? null;

  useEffect(() => {
    if (!sub || !SYNC_ENABLED) return;
    const instance = new SyncEngine({
      mode: { kind: 'account', sub, email: '' },
      syncEnabled: SYNC_ENABLED,
      apiUrl: API_URL,
      dataKey: storageKey,
      initialData: dataRef.current,
      getData: () => dataRef.current,
      onRemoteData: (data) => applyRef.current(data),
      onStatus: setStatus,
      getToken: () => validToken(sub),
      requestToken: requestSilentToken,
    });
    engine.current = instance;
    instance.syncNow();

    const kick = () => instance.syncNow();
    const onVisible = () => {
      if (document.visibilityState === 'visible') instance.syncNow();
    };
    const stopSignIn = onSignIn((token) => {
      if (token.sub === sub) instance.syncNow();
    });
    window.addEventListener('focus', kick);
    window.addEventListener('online', kick);
    window.addEventListener('offline', kick);
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      stopSignIn();
      window.removeEventListener('focus', kick);
      window.removeEventListener('online', kick);
      window.removeEventListener('offline', kick);
      document.removeEventListener('visibilitychange', onVisible);
      instance.dispose();
      engine.current = null;
    };
  }, [sub, storageKey, dataRef]);

  // Before the first round reports, show syncing
  return { status: sub ? (status ?? 'syncing') : null, engine };
}
