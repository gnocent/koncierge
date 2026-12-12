<script lang="ts">
  // The life of the internal topics of an application over 15 days: one line by topic, a plain bar while it is written, a hatched one
  // from its last write. A topic unchanged all along is folded in a count. Said as a fact (written, quiet since), never as a cause.
  import type { StreamApp } from '../lib/api';
  import { dateTime, duration } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { cut, limited, LIMITS } from '../lib/streams';
  import CurveIcon from './CurveIcon.svelte';

  let { app, base, keep }: { app: StreamApp; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  const DAY = 86400000;
  const SPAN = 15 * DAY;
  const lives = $derived(app.lives ?? []);
  const t1 = $derived(app.at);
  // The axis starts where the history starts when it is shorter than the 15 days; never before.
  const t0 = $derived(app.history_start && app.history_start > t1 - SPAN ? Math.min(app.history_start, t1 - 1) : t1 - SPAN);
  // The title says the real length of the axis when the history is shorter than the 15 days.
  const title = $derived(t1 - t0 < SPAN ? t('streams.life.titleShort', { d: duration(t1 - t0) }) : t('streams.life.title'));
  const pos = (ms: number) => Math.min(100, Math.max(0, ((ms - t0) / (t1 - t0)) * 100));
  const change = $derived((app.changes ?? []).at(-1));
  const when = $derived(change ? (change.lo && change.lo < change.at ? t('streams.life.when.between', { lo: dateTime(change.lo), at: dateTime(change.at) }) : t('streams.life.when.at', { at: dateTime(change.at) })) : '');
  const since = (l: (typeof lives)[number]) => l.last_write || l.open_since || 0;
  // A topic is told when it is not written, or when it appeared within the period; the others are folded.
  const told = (l: (typeof lives)[number]) => l.status !== 'live' || (l.appeared ?? 0) > t0;
  const shown = $derived(lives.filter(told));
  // At most 6 lines (figure 2c); the others are counted in a block that opens on click.
  const folded = $derived(lives.length - limited(shown, LIMITS.topics).shown.length);
  // Quiet because of the change: a topic whose exact last write is within 30 min of it (between its two bounds); an unknown write, an open-since or no change is not counted.
  const NEAR = 30 * 60_000;
  const quiet = $derived(change ? lives.filter((l) => l.status !== 'live' && l.status !== 'unknown' && !!l.last_write && l.last_write >= change.lo - NEAR && l.last_write <= change.at + NEAR).length : 0);
  const allWritten = $derived(lives.every((l) => l.status === 'live' && l.last_write));
  const born = $derived(change ? lives.filter((l) => (l.appeared ?? 0) >= change.lo).length : 0);
  let all = $state(false);
  const rows = $derived(all ? lives : limited(shown, LIMITS.topics).shown);
  const say = (l: (typeof lives)[number]) => {
    const w = since(l);
    if (l.status === 'live') return t(l.last_write ? 'streams.life.live' : 'streams.life.unknown');
    if (l.status === 'abandoned') return t('streams.life.abandoned');
    if (l.status === 'unknown' || !w) return t('streams.life.unknown');
    if (l.status === 'idle') return t('streams.life.idle', { at: dateTime(w) });
    return t(l.last_write ? 'streams.life.silent' : 'streams.life.silentSince', { at: dateTime(w) });
  };
  const from = (l: (typeof lives)[number]) => (l.appeared && l.appeared > t0 ? pos(l.appeared) : 0);
  const to = (l: (typeof lives)[number]) => (l.status === 'live' ? 100 : since(l) ? pos(since(l)) : 0);
</script>

{#if lives.length}
  <section class="panel life" data-slot="life" data-app={app.name} data-testid="stream-life">
    <h3 data-testid="stream-life-title">{title}</h3>
    <p data-testid="stream-life-say">
      {#if change}<b>{tn('streams.life.changed', born, { when, m: quiet })}</b>{#if change.disappeared?.length} {tn('streams.life.gone', change.disappeared.length)}{/if}
      {:else if app.changes == null}{t('streams.life.nohistory')}
      {:else if allWritten}{t('streams.life.calm')}{/if}
    </p>
    {#if !change && app.changes != null && app.history_start}<p class="muted small" data-testid="stream-life-start">{t('streams.life.start', { at: dateTime(t0) })}</p>{/if}
    {#each rows as l (l.topic)}
      {@const a = from(l)}
      {@const b = to(l)}
      <div class="line" data-testid="stream-life-topic" data-topic={l.topic} data-status={l.status}>
        <span class="nm" title={l.topic}><CurveIcon name="cylinder" size={14} /><span class="mono">{cut(l.topic, 38, true)}</span></span>
        <svg class="track" viewBox="0 0 100 10" preserveAspectRatio="none" height="10" aria-hidden="true">
          <rect class="rail" x="0" y="3" width="100" height="4" />
          {#if change}<path class="chg" d="M{pos(change.at)},0V10" />{/if}
          {#if b > a}<rect class="on" x={a} y="1" width={b - a} height="8" />{/if}
          {#if l.status !== 'live' && l.status !== 'unknown' && since(l)}<rect class="off {l.status}" x={b} y="1" width={Math.max(0, 100 - b)} height="8" />{/if}
          {#if l.status === 'unknown'}<rect class="off unknown" x={a} y="1" width={100 - a} height="8" />{/if}
        </svg>
        <span class="muted small" data-testid="stream-life-status">{say(l)}</span>
      </div>
    {/each}
    <div class="line axis" data-testid="stream-life-axis"><span></span><span class="ax muted small"><span>{dateTime(t0)}</span><span>{dateTime(t1)}</span></span><span></span></div>
    <div class="acts">
      {#if folded > 0 && !all}<button class="act" onclick={() => (all = true)} data-testid="stream-life-more">{tn('streams.life.others', folded)} ▾</button>
      {:else if all && folded > 0}<button class="act" onclick={() => (all = false)}>{t('streams.life.fold')} ▴</button>{/if}
      {#if change}<a data-go class="act" href={keep(`${base}/events`, change ? { at: String(change.at) } : undefined)} data-testid="stream-life-events"><CurveIcon name="events" size={14} /> {t('streams.life.events')}</a>{/if}
    </div>
    {#if change}<p class="muted small">{t('streams.life.nostate')}</p>{/if}
  </section>
{:else}
  <span hidden data-slot="life" data-app={app.name}></span>
{/if}

<style>
  .chg {
    stroke: var(--bad);
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
  }
  .ax {
    display: flex;
    justify-content: space-between;
  }
  .life {
    display: grid;
    gap: var(--s2);
  }
  .line {
    display: grid;
    grid-template-columns: minmax(12rem, 20rem) minmax(8rem, 1fr) minmax(10rem, 16rem);
    gap: var(--s3);
    align-items: center;
  }
  .nm {
    display: flex;
    gap: var(--s1);
    align-items: center;
    min-width: 0;
  }
  .track {
    width: 100%;
  }
  .rail {
    fill: var(--layer);
  }
  .on {
    fill: var(--accent);
  }
  .off {
    fill: var(--warn);
    fill-opacity: 0.35;
  }
  .off.abandoned {
    fill: var(--border-strong);
  }
  .off.unknown {
    fill: var(--border-strong);
    fill-opacity: 0.25;
  }
  .acts {
    display: flex;
    gap: var(--s2);
    flex-wrap: wrap;
  }
</style>
