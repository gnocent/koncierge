<script lang="ts">
  // The history of the versions, one line per machine (figure 1b); a machine whose brokers do not run the same version is unfolded
  // by broker. A broker away is hatched, a broker not read yet is dashed: before the first reading, never a version.
  import type { Versions } from '../../lib/api';
  import { timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { compareLabels, rankClass, segmentsOf, statesDiffer, type Seg } from '../../lib/versionsPure';

  let { versions, brokerHref }: { versions: Versions; brokerHref: (id: number) => string } = $props();

  interface Row { key: string; label: string; first: number; segs: Seg[] }
  const span = $derived(Math.max(1, versions.to - versions.from));
  const byId = $derived(new Map((versions.brokers ?? []).map((b) => [b.broker, b])));
  const members = (ids: number[]) => ids.map((i) => byId.get(i)).filter((b) => !!b);

  // A machine is unfolded by broker when its brokers do not run the same version, or are not in the same state (one away, lost, not read).
  const unfolded = $derived((versions.groups ?? []).filter((g) => g.mixed || statesDiffer(members(g.brokers), versions.from, versions.to)).map((g) => g.host));
  const rows = $derived.by<Row[]>(() => {
    const out: Row[] = [];
    for (const g of versions.groups ?? []) {
      if (unfolded.includes(g.host)) for (const id of g.brokers) out.push({ key: `${g.host}·${id}`, label: `${g.host} · ${id}`, first: id, segs: segmentsOf(members([id]), versions.from, versions.to) });
      else out.push({ key: g.host, label: g.host, first: g.brokers[0] ?? 0, segs: segmentsOf(members(g.brokers), versions.from, versions.to) });
    }
    return out;
  });
  const mixedHosts = $derived(unfolded);
  const labels = $derived([...new Set(rows.flatMap((r) => r.segs.map((s) => (s.st.kind === 'version' ? s.st.label : ''))).filter(Boolean))].sort((a, b) => compareLabels(b, a)));
  const ticks = $derived([0, 1, 2, 3, 4].map((i) => versions.from + (span * i) / 4));
  const pos = (ms: number) => `${(((ms - versions.from) / span) * 100).toFixed(3)}%`;
  const rank = (l: string) => labels.indexOf(l);
  const text = (s: Seg) => (s.st.kind === 'version' ? s.st.label : s.st.kind === 'down' ? t('versions.stopped') : t('versions.timeline.unknown'));
</script>

<section class="tl" data-testid="versions-timeline">
  <div class="rows">
    {#each rows as r (r.key)}
      <div class="row" data-testid="versions-row" data-row={r.key}>
        <a class="name" href={brokerHref(r.first)}>{r.label}</a>
        <div class="track">
          {#each r.segs as s}
            <a
              class="seg {s.st.kind === 'version' ? rankClass(rank(s.st.label)) : s.st.kind}"
              style:left={pos(s.from)}
              style:width={`calc(${pos(s.to)} - ${pos(s.from)})`}
              href={brokerHref(r.first)}
              data-testid="versions-seg"
              data-state={s.st.kind}
              data-version={s.st.kind === 'version' ? s.st.label : ''}
              title={s.early ? t('versions.timeline.rowEarly', { who: r.label, what: text(s), from: timeOfDay(s.from), to: timeOfDay(s.to) }) : t('versions.timeline.row', { who: r.label, what: text(s), from: timeOfDay(s.from), to: timeOfDay(s.to) })}
            >{#if s.st.kind === 'version'}{s.st.label}{/if}</a>
          {/each}
        </div>
      </div>
    {/each}
  </div>
  <div class="axis small muted">
    <span class="name"></span>
    <div class="ticks">{#each ticks as x}<span>{timeOfDay(x)}</span>{/each}</div>
  </div>
  <p class="legend small muted" data-testid="versions-timeline-legend">
    {#each labels as l, i}<span><i class="sw {rankClass(i)}"></i>{l}</span>{/each}
    {#if rows.some((r) => r.segs.some((s) => s.st.kind === 'down'))}<span><i class="sw down"></i>{t('versions.legend.stopped')}</span>{/if}
    {#if rows.some((r) => r.segs.some((s) => s.st.kind === 'unread'))}<span><i class="sw unread"></i>{t('versions.legend.unread')}</span>{/if}
  </p>
  <div class="note small muted" data-testid="versions-timeline-note">
    {#each mixedHosts as h}<p data-testid="versions-mixed-host">{t('versions.timeline.mixed', { host: h })}</p>{/each}
    <p>{t('versions.timeline.note')}</p>
    <p>{t('versions.patch.note')}</p>
  </div>
</section>

<style>
  .note {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .note p {
    margin: 0;
  }
  .tl {
    padding: var(--s3);
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .rows {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .row,
  .axis {
    display: grid;
    grid-template-columns: 8rem minmax(0, 1fr);
    gap: var(--s2);
    align-items: center;
  }
  .name {
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .track {
    position: relative;
    height: 1.6rem;
    border-radius: var(--r1);
    background: var(--layer);
    overflow: hidden;
  }
  .seg {
    position: absolute;
    top: 0;
    bottom: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: var(--t1);
    color: var(--text);
    text-decoration: none;
    overflow: hidden;
    box-sizing: border-box;
    border-right: 1px solid var(--panel);
  }
  .seg.r0,
  .sw.r0 {
    background: linear-gradient(color-mix(in srgb, var(--role-moving) 60%, var(--panel)), color-mix(in srgb, var(--role-moving) 17%, var(--panel)));
    border-top: 2px solid var(--role-moving);
  }
  .seg.r1,
  .sw.r1 {
    background: linear-gradient(color-mix(in srgb, var(--role-follower) 70%, var(--panel)), color-mix(in srgb, var(--role-follower) 22%, var(--panel)));
    border-top: 2px solid var(--role-follower);
  }
  .seg.r2,
  .sw.r2 {
    background: linear-gradient(color-mix(in srgb, var(--role-leader) 60%, var(--panel)), color-mix(in srgb, var(--role-leader) 17%, var(--panel)));
    border-top: 2px solid var(--role-leader);
  }
  .seg.r3,
  .sw.r3 {
    background: linear-gradient(color-mix(in srgb, var(--role-out) 55%, var(--panel)), color-mix(in srgb, var(--role-out) 15%, var(--panel)));
    border-top: 2px solid var(--role-out);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s4);
    margin: 0;
  }
  .sw {
    display: inline-block;
    width: 0.8rem;
    height: 0.8rem;
    margin-right: var(--s1);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    vertical-align: -0.1rem;
  }
  .sw.down {
    background: var(--role-out-pattern);
  }
  .sw.unread {
    border-style: dashed;
  }
  .seg.down {
    background: var(--role-out-pattern);
  }
  .seg.unread {
    border: 1px dashed var(--muted);
  }
  .seg:hover {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .ticks {
    display: flex;
    justify-content: space-between;
  }
</style>
