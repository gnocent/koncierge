<script module lang="ts">
  /** Where the columns of the drawing stand, in pixels. */
  export interface Columns {
    left: number;
    name: number;
    measure: number;
    b0: number;
    b1: number;
    who: number;
    end: number;
  }
</script>

<script lang="ts">
  // The alerts going on, one thin line each on the time of the night: what it is, what is measured, since when, who.
  import Card from '../../../components/frame/Card.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Glyph from '../../../components/lanes/Glyph.svelte';
  import Link from '../../../components/lanes/Link.svelte';
  import type { Snippet } from 'svelte';
  import type { AlertsNow, ChannelSetting, FollowedAlert } from '../../../lib/api/alerts';
  import { t, tn } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import type { WriteFacts } from '../../../lib/writes/alertSaid';
  import Causes from './Causes.svelte';
  import Row from './Row.svelte';
  import Sendings from './Sendings.svelte';
  import { layout, ROW, stack, type Line } from './rows';
  import { scale } from './scale';

  let { writeFacts = {}, items, summary, now, minDuration, channels, chosen, onpick, onbrowse, filtre, filtres, onfiltre, zoom }: { /** What makes the writes wait, by id of alert. */ writeFacts?: Record<string, WriteFacts>; /** The alert chosen that a second click shows alone. */ zoom?: { id: string; name: string }; filtre: Snippet; filtres: { id: string; texte: string; compte: string; on: boolean; testid: string }[]; onfiltre: (id: string) => void; /** Absent with a server that does not say them: no strip. */ channels?: ChannelSetting[] | null; items: FollowedAlert[]; summary?: AlertsNow; now: number; minDuration: number; chosen?: string; onpick: (line: Line) => void; /** A line reached with the arrows. */ onbrowse: (line: Line) => void } = $props();

  const HEAD = 34;
  /** The room of the strip of the sendings, under the lines. */
  const strip = $derived(channels ? 48 : 0);
  const font = `13px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`;

  // Up and down go from one line to the next, the cause boxes among them; Home and End to the first and the last.
  function arrows(e: KeyboardEvent) {
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0;
    if (!step && e.key !== 'Home' && e.key !== 'End') return;
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<SVGGElement>('g[data-ids]')];
    const next = all[step ? all.indexOf(document.activeElement as unknown as SVGGElement) + step : e.key === 'Home' ? 0 : all.length - 1];
    if (!next) return;
    e.preventDefault();
    next.focus();
    const ids = next.dataset.ids!.split(' ');
    const alerts = items.filter((a) => ids.includes(a.id));
    if (alerts.length) onbrowse({ key: alerts[0].id, alerts });
  }

  const more = () => router.set({ as: 'table' });

  const causes = $derived(summary?.causes ?? []);
  // The causes that have followers have their box, three at most.
  const boxable = $derived(Math.min(3, causes.filter((x) => items.some((a) => a.follows?.episode === x.episode)).length));

  /** `boxed`: the width of the boxes of the causes, 0 without one: the lines start after them. */
  function columns(w: number, boxed: number): Columns {
    const narrow = w < 1200;
    const left = boxed ? 26 + boxed + (narrow ? 34 : 48) : 14;
    const name = left + 44;
    const who = w - 14 - 192;
    const b1 = who - 16;
    const from = b1 - (narrow ? 200 : 300);
    // What the measure can spare goes to the name.
    const measure = name + Math.max(narrow ? 146 : 180, Math.min(230, from - name - (narrow ? 300 : 360)));
    const b0 = Math.max(measure + (narrow ? 186 : 230), from);
    return { left, name, measure, b0, b1, who, end: w - 14 };
  }

  function frame(w: number, h: number) {
    const room = h - HEAD - 6 - strip;
    const box = w < 1200 ? 162 : 180;
    // Fewer lines, then fewer boxes, until all of it holds.
    let blocks = boxable;
    let lines = Math.max(1, Math.floor(room / ROW));
    const read = () => {
      const l = layout(items, causes, { lines, blocks });
      const rest = l.rest.length + (l.more ? 1 : 0);
      return { l, z: stack(l.blocks.map((b) => b.lines.length), rest, room) };
    };
    let { l, z } = read();
    while (z.need > room && (lines > 1 || blocks > 0)) {
      if (lines > blocks + 2) lines--;
      else if (blocks > 0) blocks--;
      else lines--;
      ({ l, z } = read());
    }
    const boxed = l.blocks.length;
    const c = columns(w, boxed ? box : 0);
    const s = scale({ starts: items.map((a) => a.since), causes: causes.map((x) => x.at), now, x0: c.b0, x1: c.b1 });
    const pad = boxed ? 6 : 0;
    const place = (list: Line[], y: number, hh: number, n: number) => list.map((line, i) => ({ line, y: y + (boxed ? (hh - n * z.rh) / 2 : 0) + (i + 0.5) * z.rh }));
    const drawnBlocks = l.blocks.map((b, i) => {
      const y = HEAD + z.blocks[i].y;
      return { cause: b.cause, y, h: z.blocks[i].h, rows: place(b.lines, y, z.blocks[i].h, b.lines.length) };
    });
    const rest = z.rest ? { y: HEAD + z.rest.y, h: z.rest.h } : undefined;
    const n = l.rest.length + (l.more ? 1 : 0);
    const rows = rest ? place(l.rest, rest.y, rest.h, n) : [];
    const moreY = rest ? rest.y + pad + (l.rest.length + 0.5) * z.rh : 0;
    // Those of a cause left without a box are not « not linked ».
    const linked = l.rest.some((x) => x.alerts[0].follows);
    return { c, s, box, blocks: drawnBlocks, rest, rows, more: l.more, moreY, rh: z.rh, linked };
  }
</script>

{#snippet bad()}<svg width="12" height="12" aria-hidden="true"><Glyph tone="bad" x={6} y={6} r={4.5} /></svg>{/snippet}
{#snippet warn()}<svg width="12" height="12" aria-hidden="true"><Glyph tone="warn" x={6} y={7} r={4.5} /></svg>{/snippet}
{#snippet nobody()}<svg width="12" height="12" aria-hidden="true"><Glyph tone="nobody" x={6} y={6} r={4.5} /></svg>{/snippet}
{#snippet person()}<svg width="12" height="12" aria-hidden="true"><Glyph tone="person" x={6} y={6} r={4.5} /></svg>{/snippet}
{#snippet followed()}<svg width="22" height="12" aria-hidden="true"><Link from={{ x: 2, y: 10 }} to={{ x: 20, y: 3 }} tie="established" n={4} /></svg>{/snippet}
{#snippet sameTime()}<svg width="22" height="12" aria-hidden="true"><Link from={{ x: 2, y: 10 }} to={{ x: 20, y: 3 }} tie="time" /></svg>{/snippet}
{#snippet hushed()}<svg width="14" height="14" aria-hidden="true"><DrawPicto name="bell-off" x={0} y={0} size={14} /></svg>{/snippet}

<Card testid="alerts-card" plein {filtre} {onfiltre} filtres={filtres.map((f) => ({ ...f, signe: { 'sev:severe': bad, 'sev:watch': warn, 'status:untaken': nobody }[f.id] }))} legende={[
  { signe: person, texte: t('anow.legend.taken') },
  ...(boxable && items.some((a) => a.follows?.how === 'established') ? [{ signe: followed, texte: t('anow.legend.established') }] : []),
  ...(boxable && items.some((a) => a.follows?.how === 'time') ? [{ signe: sameTime, texte: t('anow.legend.time') }] : []),
  ...(items.some((a) => a.silenced) ? [{ signe: hushed, texte: t('anow.legend.silenced') }] : []),
]}>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="drawing" data-testid="alerts" onkeydown={arrows}>
    <DrawBox label={t('alerts.running')} minH={HEAD + 6 + strip + Math.min(items.length, 10) * ROW + boxable * 66}>
      {#snippet children(w, h)}
        {@const f = frame(w, h)}
          <g>
            {#if f.blocks.length}<text class="m" x="26" y="22">{t('anow.col.cause')}</text>{/if}
            <text class="m" x={f.c.name} y="22">{t('anow.col.object')}</text>
            <text class="m" x={f.c.measure} y="22">{t('anow.col.measure')}</text>
            <text class="m" x={f.c.b0} y="22">{t('anow.col.opened')}</text>
            <text class="m" x={f.c.b1} y="22" text-anchor="end">{t('anow.col.now')}</text>
          </g>
          <Causes {zoom} blocks={f.blocks} {items} width={w} box={f.box} to={f.c.left + 4} {now} {font} {chosen} {onpick} />
          {#if f.blocks.length && f.rest}
            <rect class="unlinked" x="14" y={f.rest.y} width={w - 28} height={f.rest.h} rx="12" />
            <text class="b" x="28" y={f.rest.y + f.rest.h / 2 + 4.5}>{t(f.linked ? 'anow.others' : 'anow.nolink')}</text>
          {/if}
          {#each [...f.blocks.flatMap((b) => b.rows), ...f.rows] as r (r.line.key)}
            <Row facts={writeFacts[r.line.alerts[0].id]} line={r.line} y={r.y} h={f.rh} c={f.c} s={f.s} {now} {minDuration} {channels} {font} chosen={r.line.alerts.some((a) => a.id === chosen)} {onpick} zoom={zoom && r.line.alerts[0].id === zoom.id ? zoom.name : undefined} />
          {/each}
          {#if f.more}<text class="more" x={f.c.name} y={f.moreY + 4.5} role="button" tabindex="0" onclick={more} onkeydown={(e) => e.key === 'Enter' && more()}>{tn('anow.more', f.more)} ↗</text>{/if}
          {#if channels}<Sendings {channels} {now} y={h - 46} width={w} {font} />{/if}
      {/snippet}
    </DrawBox>
  </div>
</Card>

<style>
  .drawing {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .unlinked {
    fill: color-mix(in srgb, var(--muted) 8%, var(--surface));
  }
  .more {
    cursor: pointer;
    font-weight: 600;
  }
</style>
