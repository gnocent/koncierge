// The page of a machine: the room its drawing gives to the disks under each broker and to « the machine », the disks of
// a broker, and what the agent of the machine says. Pure; a figure that is not known is null, never 0.
import type { MapBroker } from '../../../lib/api/home.ts';
import { BOX, clamp, gapsAt, HEAD, STRIP, type Box, type MachinePlace, type RackPlace } from '../board/plan.ts';

export interface Disk {
  /** The last part of the directory; '' for the one disk of a broker. */
  name: string;
  v: number | null;
  used: number | null;
  total: number | null;
  offline: boolean;
}

const leaf = (dir: string) => dir.split('/').filter(Boolean).at(-1) ?? dir;

/** One disk per log directory of a broker; its whole disk when the directories are not said. */
export function brokerDisks(b: MapBroker): Disk[] {
  const dirs = b.dirs ?? [];
  if (dirs.length > 1) {
    return dirs.map((d) => {
      const known = !d.offline && d.total > 0;
      return { name: leaf(d.dir), v: known ? d.used / d.total : null, used: known ? d.used : null, total: known ? d.total : null, offline: !!d.offline };
    });
  }
  const offline = !!dirs[0]?.offline;
  const known = !b.lost && !offline && b.disk_total > 0;
  const used = b.disk_total - b.disk_usable;
  return [{ name: dirs[0] ? leaf(dirs[0].dir) : '', v: known ? used / b.disk_total : null, used: known ? used : null, total: known ? b.disk_total : null, offline }];
}

export const GAP = 8;
const PANEL = 170;

export interface MachineRoom {
  tiles: (Box & { id: number })[];
  /** Under each tile: where its disks stand. */
  disks: (Box & { id: number })[];
  panel: Box;
}

/** The brokers in a row (two when narrow), their disks below them, « the machine » on the right, or below when narrow. */
export function machineRoom(m: MachinePlace): MachineRoom {
  const ids = m.tiles.map((t) => t.id);
  const beside = m.w >= 560;
  const top = m.y + m.head;
  const full = m.h - m.head - 8;
  const w = m.w - 16 - (beside ? PANEL + GAP : 0);
  const h = full - (beside ? 0 : 240 + GAP);
  const cols = Math.max(1, Math.min(ids.length, Math.floor((w + GAP) / (44 + GAP))));
  const rows = Math.max(1, Math.ceil(ids.length / cols));
  const cw = (w - (cols - 1) * GAP) / cols;
  const rh = (h - (rows - 1) * GAP) / rows;
  const under = Math.max(80, Math.min(220, rh * 0.36));
  const cell = (id: number, i: number) => ({ id, x: m.x + 8 + (i % cols) * (cw + GAP), y: top + Math.floor(i / cols) * (rh + GAP), w: cw });
  return {
    tiles: ids.map((id, i) => ({ ...cell(id, i), h: rh - under })),
    disks: ids.map((id, i) => { const c = cell(id, i); return { ...c, y: c.y + rh - under, h: under }; }),
    panel: beside ? { x: m.x + m.w - 8 - PANEL, y: top, w: PANEL, h: full } : { x: m.x + 8, y: top + h + GAP, w, h: 240 },
  };
}

// The page of a machine: its boxes are wider than those of the room, since they are few and near.
const NEAR = { w: 420, h: BOX.top.h };
const UNDER = [112, 150];
const NAME = 28;

/**
 * The same rule as the room: brokers of a size that fits them in a row, their disks under them, « the machine » beside, all
 * centred. Null when they do not fit so: the machine then fills its room.
 */
export function airMachine(rack: string, machine: { name: string; brokers: number[] }, { width, top, bottom }: { width: number; top: number; bottom: number }): { rack: RackPlace; room: MachineRoom } | null {
  const n = machine.brokers.length;
  const roomW = width - 28;
  const roomH = bottom - top;
  const tight = gapsAt(0);
  const loose = gapsAt(1);
  const wide = (g: typeof tight) => (roomW - 2 * g.inRack - 2 * g.inMachine - PANEL - g.machines - (n - 1) * g.brokers) / n;
  const high = (g: typeof tight) => roomH - HEAD - 2 * g.above - NAME - g.inMachine - g.below - STRIP;
  const now = wide(tight);
  if (width < 600 || now < BOX.low.w) return null;
  const then = wide(loose);
  const f = clamp((now - Math.min(NEAR.w, (now + BOX.low.w) / 2)) / (now - then), 0, 1);
  const g = gapsAt(f);
  const w = Math.min(NEAR.w, wide(g));
  const under = clamp(high(g) * 0.36, UNDER[0], UNDER[1]);
  const h = Math.min(NEAR.h, high(g) - under);
  if (h < 150) return null;
  const mw = n * w + (n - 1) * g.brokers + g.machines + PANEL + 2 * g.inMachine;
  const mh = NAME + g.above + h + under + g.inMachine;
  const rw = mw + 2 * g.inRack;
  const rh = HEAD + g.above + mh + g.below + STRIP;
  const x = 14 + (roomW - rw) / 2;
  const y = top + Math.max(0, roomH - rh) / 3;
  const mx = x + g.inRack;
  const my = y + HEAD + g.above;
  const ty = my + NAME + g.above;
  const tiles = machine.brokers.map((id, i) => ({ id, x: mx + g.inMachine + i * (w + g.brokers), y: ty, w, h }));
  return {
    rack: { name: rack, x, y, w: rw, h: rh, strip: STRIP, machines: [{ name: machine.name, x: mx, y: my, w: mw, h: mh, head: NAME, tiles }] },
    room: { tiles, disks: tiles.map((t) => ({ ...t, y: ty + h, h: under })), panel: { x: mx + mw - g.inMachine - PANEL, y: ty, w: PANEL, h: h + under } },
  };
}

/** The machine that does not fit at its size takes the whole frame: `machineRoom` cuts what it draws out of it. */
export function wholeMachine(rack: string, machine: { name: string; brokers: number[] }, { width, top, bottom }: { width: number; top: number; bottom: number }): RackPlace {
  const x = 14, w = width - 28, h = bottom - top;
  const strip = h > 250 ? STRIP : 0;
  const mh = h - HEAD - (strip ? strip + 4 : 10);
  const tiles = machine.brokers.map((id) => ({ id, x: 0, y: 0, w: 0, h: 0 }));
  return { name: rack, x, y: top, w, h, strip, machines: [{ name: machine.name, x: x + 14, y: top + HEAD, w: w - 28, h: mh, head: mh > 130 ? NAME : 21, tiles }] };
}

export interface HostFacts {
  agent: 'ok' | 'mute' | 'none';
  cpu: number | null;
  cores: number | null;
  memory: number | null;
  memoryTotal: number | null;
  /** The file system of `/`, else the fullest one that holds no log directory. */
  system: { mount: string; v: number; size: number | null } | null;
}

interface HostRow { metric: string; item?: string; value?: number | null }

export function hostFacts(answer: { state?: { ok: boolean }; items: HostRow[] } | null, logDirs: string[]): HostFacts {
  const items = answer?.items ?? [];
  const one = (metric: string, item?: string) => items.find((r) => r.metric === metric && (item === undefined || r.item === item))?.value ?? null;
  const mounts = items.filter((r) => r.metric === 'fs_used_ratio' && r.item && r.value != null);
  const system = mounts.find((r) => r.item === '/') ?? mounts.filter((r) => !logDirs.some((d) => d === r.item || d.startsWith(`${r.item}/`))).sort((a, b) => b.value! - a.value!)[0];
  return {
    agent: answer?.state && !answer.state.ok ? 'mute' : items.length ? 'ok' : 'none',
    cpu: one('cpu_busy'),
    cores: one('cpu_cores'),
    memory: one('memory_used_ratio'),
    memoryTotal: one('memory_total_bytes'),
    system: system ? { mount: system.item!, v: system.value!, size: one('fs_size_bytes', system.item) } : null,
  };
}
