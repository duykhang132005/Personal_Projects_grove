import type { GardenState, GroveData, Project, Task } from '../types';
import { normalizeGroveData } from './storage';
import type { Mode } from './session';

// Sync for signed-in accounts. Grove keeps saving to localStorage first; this
// module records what changed (the outbox), sends it to POST /api/sync with
// the last cursor, and folds the server's reply back into local data.
// Demo mode never creates an engine, so demo data is never uploaded.

export interface SyncRecord {
  id: string;
  updatedAt: string;
  deletedAt?: string;
  data?: Task | Project;
}

export interface SyncGarden {
  updatedAt: string;
  data: GardenState;
}

/** Local changes not yet confirmed by the server, latest change per id */
export interface Outbox {
  tasks: Record<string, SyncRecord>;
  projects: Record<string, SyncRecord>;
  garden: SyncGarden | null;
}

export interface SyncMeta {
  /** Server seq from the last successful sync; 0 means never synced */
  cursor: number;
  outbox: Outbox;
}

export interface PushBody {
  since: number;
  tasks: SyncRecord[];
  projects: SyncRecord[];
  garden?: SyncGarden;
}

export interface ServerChanges {
  tasks?: SyncRecord[] | null;
  projects?: SyncRecord[] | null;
  garden?: SyncGarden | null;
  seq: number;
}

export type SyncStatus = 'idle' | 'syncing' | 'waking' | 'offline' | 'error' | 'signin';

export function emptyOutbox(): Outbox {
  return { tasks: {}, projects: {}, garden: null };
}

export function outboxSize(outbox: Outbox): number {
  return (
    Object.keys(outbox.tasks).length +
    Object.keys(outbox.projects).length +
    (outbox.garden ? 1 : 0)
  );
}

/** Only signed-in accounts sync; demo data stays in the browser */
export function canUpload(mode: Mode | null, syncEnabled: boolean): boolean {
  return syncEnabled && mode?.kind === 'account';
}

function byId<T extends { id: string }>(items: T[]): Map<string, T> {
  return new Map(items.map((item) => [item.id, item]));
}

function diffList<T extends Task | Project>(
  before: T[],
  after: T[],
  now: string,
  into: Record<string, SyncRecord>
): Record<string, SyncRecord> {
  const out = { ...into };
  const old = byId(before);
  const next = byId(after);
  for (const [id, item] of next) {
    const prev = old.get(id);
    if (!prev || JSON.stringify(prev) !== JSON.stringify(item)) {
      out[id] = { id, updatedAt: now, data: item };
    }
  }
  for (const id of old.keys()) {
    if (!next.has(id)) out[id] = { id, updatedAt: now, deletedAt: now };
  }
  return out;
}

/**
 * Adds every difference between two snapshots to the outbox. Records are
 * stamped with the time the change was seen, so an Undo that puts back an
 * old copy still counts as the newest edit. Removed items become tombstones.
 */
export function recordChanges(outbox: Outbox, before: GroveData, after: GroveData, now: string): Outbox {
  if (before === after) return outbox;
  const gardenChanged =
    after.garden !== undefined && JSON.stringify(before.garden) !== JSON.stringify(after.garden);
  return {
    tasks: diffList(before.tasks, after.tasks, now, outbox.tasks),
    projects: diffList(before.projects, after.projects, now, outbox.projects),
    garden: gardenChanged ? { updatedAt: now, data: after.garden! } : outbox.garden,
  };
}

export function buildPushBody(meta: SyncMeta): PushBody {
  const body: PushBody = {
    since: meta.cursor,
    tasks: Object.values(meta.outbox.tasks),
    projects: Object.values(meta.outbox.projects),
  };
  if (meta.outbox.garden) body.garden = meta.outbox.garden;
  return body;
}

/** Drops outbox entries the server accepted, unless they changed again while the request was out */
export function ackOutbox(outbox: Outbox, sent: PushBody): Outbox {
  const drop = (pending: Record<string, SyncRecord>, done: SyncRecord[]) => {
    const out = { ...pending };
    for (const r of done) {
      if (out[r.id]?.updatedAt === r.updatedAt) delete out[r.id];
    }
    return out;
  };
  return {
    tasks: drop(outbox.tasks, sent.tasks),
    projects: drop(outbox.projects, sent.projects),
    garden: sent.garden && outbox.garden?.updatedAt === sent.garden.updatedAt ? null : outbox.garden,
  };
}

function newer(a: string, b: string): boolean {
  return Date.parse(a) > Date.parse(b);
}

function effective(r: SyncRecord): string {
  return r.deletedAt && newer(r.deletedAt, r.updatedAt) ? r.deletedAt : r.updatedAt;
}

function applyList<T extends Task | Project>(
  items: T[],
  incoming: SyncRecord[],
  pending: Record<string, SyncRecord>
): { items: T[]; changed: boolean } {
  let list = items;
  let changed = false;
  for (const r of incoming) {
    const local = pending[r.id];
    // A local edit made after this server copy is still waiting to be sent
    if (local && newer(effective(local), effective(r))) continue;
    const index = list.findIndex((item) => item.id === r.id);
    if (r.deletedAt) {
      if (index === -1) continue;
      list = list.filter((item) => item.id !== r.id);
    } else if (r.data && typeof r.data === 'object') {
      const item = { ...(r.data as T), id: r.id };
      if (index === -1) list = [...list, item];
      else if (JSON.stringify(list[index]) === JSON.stringify(item)) continue;
      else list = list.map((existing, i) => (i === index ? item : existing));
    } else {
      continue;
    }
    changed = true;
  }
  return { items: list, changed };
}

/**
 * Folds the server's reply into local data with last-write-wins: server
 * records replace local ones unless a newer local edit is still pending,
 * and tombstones remove items. Returns the new data and cursor.
 */
export function applyServerChanges(
  data: GroveData,
  outbox: Outbox,
  reply: ServerChanges
): { data: GroveData; cursor: number; changed: boolean } {
  const tasks = applyList(data.tasks, reply.tasks ?? [], outbox.tasks);
  const projects = applyList(data.projects, reply.projects ?? [], outbox.projects);
  let garden = data.garden;
  let gardenChanged = false;
  const g = reply.garden;
  if (
    g &&
    g.data &&
    !(outbox.garden && newer(outbox.garden.updatedAt, g.updatedAt)) &&
    JSON.stringify(g.data) !== JSON.stringify(data.garden)
  ) {
    garden = g.data;
    gardenChanged = true;
  }
  const changed = tasks.changed || projects.changed || gardenChanged;
  const next = changed
    ? normalizeGroveData({ ...data, tasks: tasks.items, projects: projects.items, garden })
    : data;
  return { data: next, cursor: Math.max(0, reply.seq), changed };
}

function isMeta(value: unknown): value is SyncMeta {
  const v = value as SyncMeta | null;
  return Boolean(v) && typeof v!.cursor === 'number' && Boolean(v!.outbox) && typeof v!.outbox.tasks === 'object';
}

export function loadMeta(storage: Storage, key: string): SyncMeta {
  try {
    const parsed = JSON.parse(storage.getItem(key) ?? 'null') as unknown;
    if (isMeta(parsed)) {
      return {
        cursor: parsed.cursor,
        outbox: {
          tasks: parsed.outbox.tasks ?? {},
          projects: parsed.outbox.projects ?? {},
          garden: parsed.outbox.garden ?? null,
        },
      };
    }
  } catch {
    // Broken meta: start over; a full pull with cursor 0 is safe
  }
  return { cursor: 0, outbox: emptyOutbox() };
}

export function saveMeta(storage: Storage, key: string, meta: SyncMeta): void {
  try {
    storage.setItem(key, JSON.stringify(meta));
  } catch {
    // Quota: the next change tries again
  }
}

export function syncMetaKey(dataKey: string): string {
  return `${dataKey}-sync`;
}

/** Thrown for 401: the ID token is missing, expired or rejected */
export class AuthError extends Error {}

export interface SyncEngineOptions {
  mode: Mode | null;
  syncEnabled: boolean;
  apiUrl: string;
  dataKey: string;
  initialData: GroveData;
  /** Latest local data (the provider's state) */
  getData: () => GroveData;
  /** Puts merged server data into the app */
  onRemoteData: (data: GroveData) => void;
  onStatus: (status: SyncStatus) => void;
  /** A valid ID token, or null when a new sign-in is needed */
  getToken: () => string | null;
  /** Asks Google for a fresh token (silent when possible) */
  requestToken?: () => void;
  fetchImpl?: typeof fetch;
  storage?: Storage;
  now?: () => string;
  isOnline?: () => boolean;
  setTimer?: (fn: () => void, ms: number) => unknown;
  clearTimer?: (id: unknown) => void;
}

const DEBOUNCE_MS = 1500;
/** Show "waking up the server" when /healthz has not answered by then */
const SLOW_MS = 3000;
/** Render's free tier can take close to a minute to start */
const WAKE_TIMEOUT_MS = 75000;
const REQUEST_TIMEOUT_MS = 30000;
const MAX_BACKOFF_MS = 60000;
const IDLE_SLEEP_MS = 10 * 60 * 1000;

export class SyncEngine {
  private readonly opts: SyncEngineOptions;
  private readonly fetchImpl: typeof fetch;
  private readonly storage: Storage;
  private readonly now: () => string;
  private readonly isOnline: () => boolean;
  private readonly setTimer: (fn: () => void, ms: number) => unknown;
  private readonly clearTimer: (id: unknown) => void;
  private readonly metaKey: string;
  private meta: SyncMeta;
  /** Snapshot the outbox already accounts for */
  private base: GroveData;
  private status: SyncStatus = 'idle';
  private running = false;
  private again = false;
  private awake = false;
  private failures = 0;
  private lastOk = 0;
  private timer: unknown = null;
  private disposed = false;

  constructor(opts: SyncEngineOptions) {
    if (!canUpload(opts.mode, opts.syncEnabled)) {
      throw new Error('Sync is only for signed-in accounts');
    }
    this.opts = opts;
    this.fetchImpl = opts.fetchImpl ?? ((...args) => fetch(...args));
    this.storage = opts.storage ?? localStorage;
    this.now = opts.now ?? (() => new Date().toISOString());
    this.isOnline =
      opts.isOnline ?? (() => typeof navigator === 'undefined' || navigator.onLine !== false);
    this.setTimer = opts.setTimer ?? ((fn, ms) => setTimeout(fn, ms));
    this.clearTimer = opts.clearTimer ?? ((id) => clearTimeout(id as ReturnType<typeof setTimeout>));
    this.metaKey = syncMetaKey(opts.dataKey);
    this.meta = loadMeta(this.storage, this.metaKey);
    this.base = opts.initialData;
  }

  get cursor(): number {
    return this.meta.cursor;
  }

  get outbox(): Outbox {
    return this.meta.outbox;
  }

  /** Call after every local save; queues a sync shortly after edits stop */
  noteLocal(data: GroveData): void {
    if (this.capture(data)) this.schedule(DEBOUNCE_MS);
  }

  /** Sync now (on load, focus, online, or a new token) */
  syncNow(): void {
    this.schedule(0);
  }

  dispose(): void {
    this.disposed = true;
    if (this.timer !== null) this.clearTimer(this.timer);
    this.timer = null;
  }

  private capture(data: GroveData): boolean {
    if (data === this.base) return false;
    const outbox = recordChanges(this.meta.outbox, this.base, data, this.now());
    this.base = data;
    if (outbox === this.meta.outbox) return false;
    this.meta = { ...this.meta, outbox };
    saveMeta(this.storage, this.metaKey, this.meta);
    return true;
  }

  private setStatus(status: SyncStatus): void {
    if (this.disposed || status === this.status) return;
    this.status = status;
    this.opts.onStatus(status);
  }

  private schedule(ms: number): void {
    if (this.disposed) return;
    if (this.timer !== null) this.clearTimer(this.timer);
    this.timer = this.setTimer(() => {
      this.timer = null;
      void this.run();
    }, ms);
  }

  /** One sync round: wake the server if needed, push the outbox, apply the reply */
  async run(): Promise<void> {
    if (this.disposed) return;
    if (this.running) {
      this.again = true;
      return;
    }
    if (!this.isOnline()) {
      this.setStatus('offline');
      return;
    }
    const token = this.opts.getToken();
    if (!token) {
      this.setStatus('signin');
      this.opts.requestToken?.();
      return;
    }
    this.running = true;
    this.setStatus('syncing');
    try {
      // Render's free tier sleeps after about 15 idle minutes
      if (Date.now() - this.lastOk > IDLE_SLEEP_MS) this.awake = false;
      if (!this.awake) await this.wake();
      await this.pushPull(token);
      this.failures = 0;
      this.lastOk = Date.now();
      this.setStatus('idle');
    } catch (err) {
      if (err instanceof AuthError) {
        this.setStatus('signin');
        this.opts.requestToken?.();
      } else {
        this.failures += 1;
        const wasAwake = this.awake;
        // Any failure may mean the server went back to sleep
        this.awake = false;
        if (!this.isOnline()) {
          this.setStatus('offline');
          this.schedule(MAX_BACKOFF_MS);
        } else if (!wasAwake && this.failures <= 4) {
          // Cold start: keep the gentle status and try again soon
          this.setStatus('waking');
          this.schedule(3000);
        } else {
          this.setStatus('error');
          this.schedule(Math.min(MAX_BACKOFF_MS, 2000 * 2 ** this.failures));
        }
      }
    } finally {
      this.running = false;
      if (this.again && !this.disposed) {
        this.again = false;
        this.schedule(0);
      }
    }
  }

  private async request(path: string, init: RequestInit, timeoutMs: number): Promise<Response> {
    const controller = new AbortController();
    const t = this.setTimer(() => controller.abort(), timeoutMs);
    try {
      return await this.fetchImpl(`${this.opts.apiUrl}${path}`, { ...init, signal: controller.signal });
    } finally {
      this.clearTimer(t);
    }
  }

  /** GET /healthz once per session; a slow answer usually means a Render cold start */
  private async wake(): Promise<void> {
    const slow = this.setTimer(() => this.setStatus('waking'), SLOW_MS);
    try {
      const res = await this.request('/healthz', { method: 'GET' }, WAKE_TIMEOUT_MS);
      if (!res.ok) throw new Error(`healthz ${res.status}`);
      this.awake = true;
      this.setStatus('syncing');
    } finally {
      this.clearTimer(slow);
    }
  }

  private async pushPull(token: string): Promise<void> {
    this.capture(this.opts.getData());
    const body = buildPushBody(this.meta);
    const res = await this.request(
      '/api/sync',
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify(body),
      },
      REQUEST_TIMEOUT_MS
    );
    if (res.status === 401) throw new AuthError('Sign-in expired');
    if (!res.ok) throw new Error(`sync ${res.status}`);
    const reply = (await res.json()) as ServerChanges;
    if (this.disposed) return;
    // Edits made while the request was out stay in the outbox for next time
    this.capture(this.opts.getData());
    const outbox = ackOutbox(this.meta.outbox, body);
    const applied = applyServerChanges(this.base, outbox, reply);
    this.meta = { cursor: applied.cursor, outbox };
    saveMeta(this.storage, this.metaKey, this.meta);
    if (applied.changed) {
      this.base = applied.data;
      this.opts.onRemoteData(applied.data);
    }
    if (outboxSize(outbox) > 0) this.schedule(DEBOUNCE_MS);
  }
}
