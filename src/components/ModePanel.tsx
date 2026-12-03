import { useGrove } from '../context/useGrove';
import { useSession } from '../context/session-context';
import type { SyncStatus } from '../data/sync';
import { GoogleButton } from './GoogleButton';

const STATUS_TEXT: Record<SyncStatus, string> = {
  idle: 'Synced',
  syncing: 'Syncing…',
  waking: 'Waking up the server, this can take a minute',
  offline: 'Offline, changes are saved here',
  error: 'Sync failed, retrying soon',
  signin: 'Sign in again to sync',
};

/** Sidebar block: which mode is active, sync status, and the switch */
export function ModePanel() {
  const { mode, syncEnabled, lastAccount, switchToDemo, switchToAccount, chooseAgain, signOut } =
    useSession();
  const { syncStatus } = useGrove();
  if (!syncEnabled) return null;

  if (mode.kind === 'demo') {
    return (
      <div className="mode-panel">
        <p className="mode-label">Demo mode</p>
        <p className="mode-detail">Saved only in this browser</p>
        {lastAccount ? (
          <button
            type="button"
            className="btn btn-secondary btn-sm mode-switch-btn"
            title={lastAccount.email}
            onClick={() => switchToAccount(lastAccount)}
          >
            <span className="mode-switch-label">Switch to {lastAccount.email}</span>
          </button>
        ) : (
          <button type="button" className="btn btn-secondary btn-sm" onClick={chooseAgain}>
            Sign in with Google
          </button>
        )}
      </div>
    );
  }

  return (
    <div className="mode-panel">
      <p className="mode-label">Signed in</p>
      <p className="mode-detail" title={mode.email}>
        {mode.email}
      </p>
      {syncStatus && (
        <p className={`sync-status sync-status--${syncStatus}`}>
          <span className="sync-dot" aria-hidden />
          {STATUS_TEXT[syncStatus]}
        </p>
      )}
      {syncStatus === 'signin' && <GoogleButton width={180} />}
      <div className="mode-actions">
        <button type="button" className="btn btn-secondary btn-sm" onClick={switchToDemo}>
          Switch to demo
        </button>
        <button type="button" className="btn btn-ghost btn-sm" onClick={signOut}>
          Sign out
        </button>
      </div>
    </div>
  );
}
