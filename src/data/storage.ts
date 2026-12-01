import type { GroveData } from '../types';
import { createSeedData } from './seed';
import { ensureGardenWeek, createFreshGarden } from '../utils/garden';
import { withNormalizedRecurrence } from '../utils/recurrence';

/** Key used before demo and account modes; also the default for these helpers */
export const STORAGE_KEY = 'grove-data-v1';
export const LEGACY_STORAGE_KEY = STORAGE_KEY;
export const CORRUPT_STORAGE_KEY = `${STORAGE_KEY}-corrupt`;

function backupCorruptRaw(raw: string | null, key: string): void {
  if (!raw) return;
  try {
    localStorage.setItem(`${key}-corrupt`, raw);
  } catch {
    // Quota or disabled storage must not block loading
  }
}

export function normalizeGroveData(data: GroveData): GroveData {
  return {
    ...data,
    version: data.version ?? 1,
    // Missing recurrence means "does not repeat"; malformed ones are dropped
    tasks: Array.isArray(data.tasks) ? data.tasks.map(withNormalizedRecurrence) : [],
    projects: Array.isArray(data.projects) ? data.projects : [],
    garden: ensureGardenWeek(data.garden ?? createFreshGarden()),
  };
}

/** No tasks or projects: the starting point for a signed-in account */
export function createEmptyData(): GroveData {
  return { version: 1, tasks: [], projects: [], garden: createFreshGarden() };
}

/**
 * Loads one storage key. Missing or broken data starts over with the sample
 * tasks (demo) or, when seed is false, with nothing (accounts).
 */
export function loadData(key: string = STORAGE_KEY, seed = true): GroveData {
  let raw: string | null = null;
  const fresh = () => {
    const data = seed ? createSeedData() : createEmptyData();
    saveData(data, key);
    return data;
  };
  try {
    raw = localStorage.getItem(key);
    if (!raw) return fresh();
    const parsed = JSON.parse(raw) as GroveData;
    if (!parsed.tasks || !parsed.projects) return fresh();
    const normalized = normalizeGroveData(parsed);
    // Persist week roll / missing garden so state stays consistent
    if (
      !parsed.garden ||
      parsed.garden.weekKey !== normalized.garden!.weekKey ||
      parsed.garden.weekXp !== normalized.garden!.weekXp ||
      !Array.isArray(parsed.garden.weeklyPlants) ||
      parsed.garden.currentStreak == null ||
      parsed.garden.bestStreak == null ||
      !parsed.garden.weekStart
    ) {
      saveData(normalized, key);
    }
    return normalized;
  } catch {
    backupCorruptRaw(raw, key);
    return fresh();
  }
}

export function saveData(data: GroveData, key: string = STORAGE_KEY): void {
  // Runs on every state change: also cleans recurrence (drops interval 1 and
  // dayOfMonth on non-monthly rules) before anything is persisted
  const normalized = normalizeGroveData(data);
  localStorage.setItem(key, JSON.stringify(normalized));
}

export function exportJson(data: GroveData): string {
  return JSON.stringify(normalizeGroveData(data), null, 2);
}

export function importJson(json: string, key: string = STORAGE_KEY): GroveData {
  const parsed = JSON.parse(json) as GroveData;
  if (!Array.isArray(parsed.tasks) || !Array.isArray(parsed.projects)) {
    throw new Error('Invalid Grove data: missing tasks or projects');
  }
  const normalized = normalizeGroveData(parsed);
  saveData(normalized, key);
  return normalized;
}

export function resetToSeed(key: string = STORAGE_KEY): GroveData {
  const seed = createSeedData();
  saveData(seed, key);
  return seed;
}
