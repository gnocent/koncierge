<script lang="ts">
  // The last view of the versions: one row per broker, no bare figure (the version is a pill of the colour of the map, the time since is a bar of the period, the stops are marks, the state a shape and a word).
  // It reads nothing: the rows are those of `versionRows`. Past 20 rows the block scrolls by itself.
  import { cutMiddle } from '../../lib/alerts';
  import { duration, pct } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import type { VersionRow } from '../../lib/physique/versions';
  import { rankClass } from '../../lib/versionsPure';

  let {
    rows,
    now,
    brokerHref,
    onopen,
    openId,
  }: {
    rows: VersionRow[];
    now: number;
    brokerHref: (id: number) => string;
    /** A click on the number of a broker opens its card; without it the number is a plain link. */
    onopen?: (id: number) => void;
    openId?: number | null;
  } = $props();
  const click = (e: MouseEvent, id: number) => {
    if (!onopen || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onopen(id);
  };

  type Col = 'broker' | 'version';
  let sort = $state<Col>('broker');
  let desc = $state(false);
  const pick = (c: Col) => {
    desc = c === sort ? !desc : false;
    sort = c;
  };
  // A version sorts by its rank (the newest first); a broker without a version goes last whatever the direction, ties by number.
  const sorted = $derived.by(() => {
    const dir = desc ? -1 : 1;
    return [...rows].sort((x, y) => {
      if (sort === 'broker') return (x.broker - y.broker) * dir;
      if (x.rank < 0 || y.rank < 0) return x.rank === y.rank ? x.broker - y.broker : x.rank < 0 ? 1 : -1;
      return x.rank !== y.rank ? (x.rank - y.rank) * dir : x.broker - y.broker;
    });
  });
  const MARKS = 5;
</script>

<div class="tbl" class:scroll={rows.length > 20} data-testid="versions-table-wrap">
  <table class="data" aria-label={t('phys.versions.table.label')} data-testid="versions-table">
    <thead>
      <tr>
        {#each [['broker', 'phys.versions.col.broker'], ['version', 'phys.versions.col.version']] as [id, key] (id)}
          <th aria-sort={id === sort ? (desc ? 'descending' : 'ascending') : undefined}>
            <button type="button" class="plain" aria-label={t('phys.versions.table.sort', { col: t(key as Key) })} onclick={() => pick(id as Col)} data-testid={`versions-sort-${id}`}>{t(key as Key)}{id === sort ? (desc ? ' ▼' : ' ▲') : ''}</button>
          </th>
        {/each}
        <th>{t('phys.versions.col.machine')}</th>
        <th>{t('phys.versions.col.rack')}</th>
        <th>{t('phys.versions.col.state')}</th>
        <th>{t('phys.versions.col.since')}</th>
        <th>{t('phys.versions.col.stops')}</th>
      </tr>
    </thead>
    <tbody>
      {#each sorted as r (r.broker)}
        <tr data-testid={`versions-table-row-${r.broker}`} data-broker={r.broker} data-state={r.state} class:open={openId === r.broker}>
          <td class="id"><a href={brokerHref(r.broker)} onclick={(e) => click(e, r.broker)} data-testid={`versions-table-open-${r.broker}`}>{r.broker}</a></td>
          <td>{#if r.rank >= 0}<span class="vpill {rankClass(r.rank)}" data-version={r.version}>{r.version}</span>{:else}<span class="vpill {r.state}">{t(`phys.versions.row.${r.state}` as Key)}</span>{/if}</td>
          <td class="name" title={r.machine} data-testid={`versions-table-machine-${r.broker}`}>{cutMiddle(r.machine, 14)}</td>
          <td class="name">{r.rack || t('phys.sheet.noRack')}</td>
          <td>
            <span class="st {r.state}">
              <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
                {#if r.state === 'up'}<circle cx="6" cy="6" r="5" fill="currentColor" />{:else if r.state === 'down'}<rect x="1" y="1" width="10" height="10" fill="currentColor" />{:else}<circle cx="6" cy="6" r="4.5" fill="none" stroke="currentColor" stroke-width="1.5" />{/if}
              </svg>
              {t(`phys.versions.row.${r.state}` as Key)}
            </span>
          </td>
          <td>
            {#if r.since === null}<span class="muted">—</span>{:else}
              <span class="meter" title={t('phys.versions.since.tip', { share: pct(r.share * 100) })}>
                <span class="track" aria-hidden="true"><i style:width="{Math.round(r.share * 100)}%"></i></span>
                <span class="val">{duration(Math.max(0, now - r.since))}</span>
              </span>
            {/if}
          </td>
          <td>
            <span class="marks" role="img" aria-label={tn('phys.versions.stops.label', r.stops)}>
              {#each Array(Math.min(r.stops, MARKS)) as _, i (i)}<i></i>{/each}{#if r.stops > MARKS}<b>+{r.stops - MARKS}</b>{/if}{#if r.stops === 0}<span class="muted">—</span>{/if}
            </span>
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .tbl {
    min-width: 0;
    overflow-x: auto;
  }
  .tbl.scroll {
    max-height: 28rem;
    overflow-y: auto;
  }
  table {
    font-size: var(--t2);
  }
  td {
    vertical-align: middle;
  }
  .name {
    max-width: 14ch;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .plain {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    font-weight: 600;
    cursor: pointer;
  }
  .id a {
    color: var(--accent);
    font-weight: 600;
  }
  tr.open {
    background: var(--layer);
  }
  .vpill {
    display: inline-block;
    padding: 0 var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border-strong);
    font-variant-numeric: tabular-nums;
  }
  .r0 {
    background: color-mix(in srgb, var(--role-moving) 28%, var(--panel));
    border-color: var(--role-moving);
  }
  .r1 {
    background: color-mix(in srgb, var(--role-follower) 40%, var(--panel));
    border-color: var(--role-follower);
  }
  .r2 {
    background: color-mix(in srgb, var(--role-leader) 30%, var(--panel));
    border-color: var(--role-leader);
  }
  .r3 {
    background: color-mix(in srgb, var(--role-out) 25%, var(--panel));
    border-color: var(--role-out);
  }
  .vpill.down {
    background: var(--role-out-pattern);
    border-color: var(--role-out);
  }
  .vpill.unread {
    border-style: dashed;
    color: var(--muted);
  }
  .st {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .st.up {
    color: var(--ok-ink);
  }
  .st.down {
    color: var(--bad-ink);
  }
  .st.unread {
    color: var(--muted);
  }
  .meter {
    display: grid;
    grid-template-columns: minmax(3rem, 1fr) auto;
    align-items: center;
    gap: var(--s2);
  }
  .track {
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .track i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .val {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .marks {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .marks i {
    display: inline-block;
    width: 6px;
    height: 12px;
    background: var(--bad-ink);
    border-radius: var(--r1);
  }
</style>
