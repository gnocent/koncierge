// The mode of the overlay of the zones (?zones=1). It is kept in sessionStorage, so that it survives the navigation; ?zones=0 turns it off.
// Storage may be unavailable (private window, blocked data): the mode then lasts as long as the page, and nothing throws.

const KEY = 'koncierge.zones';
const SEEN = 'koncierge.zones.seen';

function read(key: string): string | null {
  try {
    return sessionStorage.getItem(key);
  } catch {
    return null;
  }
}
function write(key: string, value: string | null) {
  try {
    if (value === null) sessionStorage.removeItem(key);
    else sessionStorage.setItem(key, value);
  } catch {
    /* storage unavailable: the memory keeps it */
  }
}

class ZonesMode {
  on = $state(read(KEY) === '1');
  /** Ids of the zones found on some screen visited during the session. */
  seen = $state<string[]>(readSeen());

  /** Applies the `zones` parameter of the address: 1 turns the mode on, 0 turns it off, anything else changes nothing. */
  apply(param: string | null) {
    if (param === '1' && !this.on) this.set(true);
    else if (param === '0' && this.on) this.set(false);
  }

  set(on: boolean) {
    this.on = on;
    write(KEY, on ? '1' : null);
    if (!on) {
      this.seen = [];
      write(SEEN, null);
    }
  }

  /** Records ids as found; stores only when something is new. */
  see(ids: string[]) {
    const fresh = ids.filter((i) => !this.seen.includes(i));
    if (!fresh.length) return;
    this.seen = [...this.seen, ...fresh];
    write(SEEN, JSON.stringify(this.seen));
  }
}

function readSeen(): string[] {
  try {
    const v = JSON.parse(read(SEEN) ?? '[]');
    return Array.isArray(v) ? v.filter((x) => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

export const zonesMode = new ZonesMode();
