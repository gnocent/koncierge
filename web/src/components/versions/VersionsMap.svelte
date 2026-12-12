<script lang="ts">
  // The cluster broker by broker, coloured by the version each one runs (figure 1a): one block per broker, grouped by machine.
  // A broker away is hatched, a broker never read is dashed and says so: a version is never guessed.
  import type { Versions } from '../../lib/api';
  import { cutMiddle } from '../../lib/alerts';
  import { t, tn, type PluralKey } from '../../lib/i18n';
  import { headline, lastLabel, rankClass, rankOf, sinceLine, standingAt, tally } from '../../lib/versions';

  let {
    versions,
    now,
    brokerHref,
    onopen,
    openId,
  }: {
    versions: Versions;
    now: number;
    brokerHref: (id: number) => string;
    /** Without it the blocks are plain links (v33); with it a click opens the card of the broker and the link stays for the others (new tab, copy). */
    onopen?: (id: number) => void;
    openId?: number | null;
  } = $props();
  const click = (e: MouseEvent, id: number) => {
    if (!onopen || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onopen(id);
  };

  const sum = $derived(tally(versions, now));
  const newest = $derived(sum.versions[0]?.label ?? '');
  const brokers = $derived(new Map((versions.brokers ?? []).map((b) => [b.broker, b])));
  const hosts = $derived(
    (versions.groups ?? []).map((g) => {
      const members = g.brokers.map((id) => brokers.get(id)).filter((b) => !!b);
      const stands = members.map((b) => standingAt(b, now));
      const onNewest = stands.filter((s) => s.kind === 'version' && s.label === newest).length;
      const state = !sum.mixed || onNewest === 0 ? '' : onNewest === members.length ? 'done' : 'going';
      return { host: g.host, rack: g.rack ?? '', members, state };
    }),
  );
  // The machines by rack (figure 1a); a cluster that gives no rack has one block without a title.
  const racks = $derived([...new Set(hosts.map((h) => h.rack))].map((rack) => ({ rack, hosts: hosts.filter((h) => h.rack === rack) })));
  const unread = $derived((versions.brokers ?? []).filter((b) => standingAt(b, now).kind === 'unread'));
  const legend = $derived(sum.versions.map((x) => x.label));
</script>

<section class="map" data-testid="versions-map">
  {#if !(versions.brokers ?? []).length}
    <p class="muted" data-testid="versions-empty">{t('versions.empty')}</p>
  {:else}
    <p class="head" data-testid="versions-headline">
      {#if sum.mixed}<b>{headline(sum)}</b> <span class="muted">{sinceLine(sum, now, versions.upgrade)}</span>{:else if !sum.versions.length}<b>{t('versions.noneRead')}</b>{:else if sum.unknownFix}<b>{t('versions.settled.unknownFix', { v: sum.line, n: sum.unknownFix })}</b>{:else}<b>{t('versions.settled', { v: newest })}</b>{/if}
    </p>
    {#each racks as r (r.rack)}
    {#if r.rack}<h3 class="rack" data-testid="versions-rack" data-rack={r.rack}>{t('versions.rack', { rack: r.rack })}</h3>{/if}
    <div class="hosts">
      {#each r.hosts as h (h.host)}
        <div class="host" data-testid="versions-host" data-host={h.host} data-state={h.state}>
          <header>
            <b title={h.host} data-testid="versions-host-name">{cutMiddle(h.host, 24)}</b>
            {#if h.state}<span class="tag {h.state}">{t(`versions.host.${h.state}` as 'versions.host.done')}</span>{/if}
          </header>
          <div class="cells">
            {#each h.members as b (b.broker)}
              {@const st = standingAt(b, now)}
              <a class="cell {st.kind === 'version' ? rankClass(rankOf(sum, st.label)) : st.kind}" href={brokerHref(b.broker)} class:open={openId === b.broker} aria-current={openId === b.broker ? 'true' : undefined} onclick={(e) => click(e, b.broker)} data-testid="versions-broker" data-menu-node={onopen ? `ver:${b.broker}` : undefined} data-broker={b.broker} data-open={openId === b.broker ? 'true' : undefined} data-state={st.kind} data-version={st.kind === 'version' ? st.label : ''} title={st.kind === 'down' ? (lastLabel(b) ? t('versions.lastKnown', { v: lastLabel(b) }) : t('versions.stopped')) : ''}>
                <span class="id">{b.broker}</span>
                <span class="v">{st.kind === 'version' ? st.label : st.kind === 'down' ? t('versions.stopped') : t('versions.unreadShort')}</span>
              </a>
            {/each}
          </div>
        </div>
      {/each}
    </div>
    {/each}
    <p class="legend small muted" data-testid="versions-legend">
      {#each legend as l, i}<span><i class="sw {rankClass(i)}"></i>{l}</span>{/each}
      {#if sum.down}<span><i class="sw down"></i>{t('versions.legend.stopped')}</span>{/if}
      {#if sum.unread}<span><i class="sw unread"></i>{t('versions.legend.unread')}</span>{/if}
    </p>
    {#each unread as b (b.broker)}
      <p class="small" data-testid="versions-unread-note"><a href={brokerHref(b.broker)}>{t('versions.unread.note', { id: b.broker })} ↗</a></p>
    {/each}
  {/if}
</section>

<style>
  .map {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .head {
    margin: 0;
  }
  .hosts {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(15rem, 1fr));
    gap: var(--s3);
  }
  .host {
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--panel);
  }
  header {
    display: flex;
    gap: var(--s2);
    align-items: center;
    margin-bottom: var(--s1);
  }
  .tag {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
  }
  .tag.done {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .tag.going {
    color: var(--warn-ink);
    border-color: var(--warn);
  }
  .cells {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: var(--s1);
  }
  .cell {
    display: flex;
    flex-direction: column;
    align-items: center;
    padding: var(--s1) 0;
    border-radius: var(--r1);
    border: 1px solid transparent;
    color: var(--text);
    text-decoration: none;
    font-size: var(--t1);
  }
  .cell .id {
    font-weight: 600;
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
  .rack {
    margin: var(--s1) 0 calc(-1 * var(--s1));
    font-size: var(--t1);
    color: var(--muted);
  }
  .cell.down {
    background: var(--role-out-pattern);
    border-color: var(--role-out);
    color: var(--surface);
  }
  .cell.unread {
    border: 1px dashed var(--muted);
    color: var(--muted);
  }
  .cell.open {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .cell:hover {
    outline: 2px solid var(--accent);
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
</style>
