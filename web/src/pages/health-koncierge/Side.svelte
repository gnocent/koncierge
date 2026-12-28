<script lang="ts">
  import Ways from '../../components/frame/Ways.svelte';
  // The right side: what to do, then the source or the cluster that is read; or all that fails.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { bolded } from '../../lib/boldNames';
  import { t, tk, tn } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import type { HealthCell, HealthSource, KonciergeHealth } from '../../lib/api/platform';
  import Cell from './Cell.svelte';
  import { merged, type ClusterRow, type Say } from './shape';

  let { data, read, todo, say, fails, onpick }: { data: KonciergeHealth; read?: { row: ClusterRow; cell?: HealthCell }; todo: string; say: Say; fails: boolean; onpick: (cluster: string, source: HealthSource) => void } = $props();

  // The names the advice says stand out: the cluster it is about, its brokers.
  const said = $derived(bolded(todo, [...data.clusters.map((c) => c.name), ...data.clusters.flatMap((c) => c.cells.flatMap((x) => (x.muted ?? []).map((id) => `broker ${id}`)))]));
  const kept = $derived(read?.row.kept);
  const weeks = $derived(kept?.weeks ?? []);
  const most = $derived(Math.max(1, ...weeks.map((w) => w.bytes)));
  const share = $derived(read && data.resources.per_day_bytes > 0 && read.row.perDay !== null ? `${Math.round((read.row.perDay / data.resources.per_day_bytes) * 100)} %` : '—');
  const size = (n: number | null | undefined) => (n === null || n === undefined ? '—' : say.size(n));
</script>

<h3>{t('frame.todo')}</h3>
<p class="todo">{#each said as part, i (i)}{#if i % 2}<b>{part}</b>{:else}{part}{/if}{/each}</p>
<hr />
{#if fails}
  <h4>{t('kb.side.fails')}</h4>
  <ul class="fails">
    {#each merged(data) as e (`${e.cluster}|${e.sample}`)}
      <li>
        <button type="button" class="act" onclick={() => onpick(e.cluster, e.sources[0])}>{e.cluster}</button>
        <span class="muted">{e.sources.map((s) => tk(`kh.source.${s}`)).join(', ')}</span>
        <span>{e.sample}</span>
        <span class="muted">{tn('kb.fails.times', e.count, { n: say.num(e.count) })}, {t('kb.fails.last', { time: say.time(e.last_at) })}</span>
      </li>
    {/each}
  </ul>
{:else if read}
  <div class="detail" data-testid="health-detail">
    <h4 class="name"><svg width="18" height="18" viewBox="0 0 18 18"><DrawPicto name="cluster" x={0} y={0} size={18} /></svg>{read.row.c.name}</h4>
    {#if read.cell}
      {#key `${read.row.c.id} ${read.cell.source}`}<Cell cluster={read.row.c} source={read.cell.source} errors={data.errors} />{/key}
    {:else}
    <dl>
      <dt>{t('kb.side.written')}</dt>
      <dd>{size(read.row.perDay)}</dd>
      <dt>{t('kb.side.share')}</dt>
      <dd>{share}</dd>
      <dt>{t('kb.side.kept')}</dt>
      <dd>{size(kept?.week_bytes)}</dd>
      <dt>{t('kb.side.marks')}</dt>
      <dd>{size(kept?.marks_bytes)}</dd>
    </dl>
    {#if weeks.length}
      <p class="muted">{t('kb.side.weeks')}</p>
      {#each weeks as w (w.key)}
        <div class="week"><span class="muted">{t('kb.side.week', { week: w.key.replace(/^\d+-W/, '') })}</span><i style:width="{Math.max(2, (w.bytes / most) * 78)}px"></i><b>{say.size(w.bytes)}</b></div>
      {/each}
    {/if}
    <Ways ways={[{ href: href(`/c/${encodeURIComponent(read.row.c.id)}`) }]} />
    {/if}
  </div>
{/if}

<style>
  /* The column already sets its parts apart: the title of what to do takes no margin of its own. */
  h3 {
    margin: 0;
    font-size: var(--t2);
  }
  p {
    font-size: var(--t2);
  }
  h4 {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .todo {
    margin: 0;
    overflow-wrap: anywhere;
  }
  hr {
    margin: var(--s3) 0;
    border: 0;
    border-top: 1px solid var(--border);
  }
  .name {
    font-size: var(--t3);
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .name svg {
    flex: none;
  }
  .detail :global(dl) {
    display: grid;
    /* A value is never cut inside a word: the labels give way first. */
    grid-template-columns: minmax(0, auto) minmax(min-content, 1fr);
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s3);
    font-size: var(--t2);
  }
  .detail :global(dt) {
    color: var(--muted);
  }
  .detail :global(dd) {
    margin: 0;
    text-align: right;
    font-weight: 600;
  }
  .week {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .week span {
    min-width: 6rem;
  }
  .week i {
    flex: 0 1 auto;
    min-width: 2px;
    height: 9px;
    border-radius: var(--r1);
    background: linear-gradient(90deg, color-mix(in srgb, var(--series-1) 35%, var(--surface)), var(--series-1));
  }
  .week b {
    flex: none;
    white-space: nowrap;
    margin-left: auto;
  }
  .fails {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s2);
    overflow-wrap: anywhere;
  }
  .fails li {
    display: grid;
    justify-items: start;
  }
  .fails button {
    font-weight: 600;
    text-align: left;
  }
</style>
