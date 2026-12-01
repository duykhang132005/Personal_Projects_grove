import { GoogleButton } from './GoogleButton';

/** First visit when sync is configured: pick the demo or a Google account */
export function Welcome({ onDemo }: { onDemo: () => void }) {
  return (
    <main className="welcome">
      <div className="welcome-card">
        <div className="brand-mark" aria-hidden>
          🌲
        </div>
        <h1 className="welcome-title">Welcome to Grove</h1>
        <p className="welcome-lead">Plan your days and grow a little garden as you finish tasks.</p>
        <div className="welcome-options">
          <section className="welcome-option" aria-labelledby="welcome-demo">
            <h2 id="welcome-demo">Try the demo</h2>
            <p className="muted-hint">Sample tasks, saved only in this browser.</p>
            <button type="button" className="btn btn-primary" onClick={onDemo}>
              Try the demo
            </button>
          </section>
          <section className="welcome-option" aria-labelledby="welcome-account">
            <h2 id="welcome-account">Use your account</h2>
            <p className="muted-hint">Your own tasks, synced across your devices.</p>
            <GoogleButton />
          </section>
        </div>
      </div>
    </main>
  );
}
