<script lang="ts">
  // The column of the fleet when no cluster is chosen: what to handle now (a line per cluster, its gravest point), what is announced, and
  // what to watch (a line per subject, the clusters under it). Every line leads to the screen where to act.
  import type { FleetAction, FleetBlock, FleetItem } from '../../lib/api/home';
  import { lineTarget } from '../../lib/fleet';
  import { count } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { shorten } from './cards';
  import Line from './Line.svelte';
  import { park, type Pt } from './park';
  import type { Words } from './says';

  interface Props {
    items: FleetItem[];
    blocks: Record<string, FleetBlock | undefined>;
    actions: { items: FleetAction[]; total: number };
    words: Words;
  }

  let { items, blocks, actions, words }: Props = $props();

  const said = $derived(park(items, blocks, actions.items, words));
  // A fleet of one cluster does not name it again on every line; the others lose what their names start with in common.
  const alone = $derived(items.length === 1);
  const cut = $derived(shorten(items.map((c) => c.name)));
  const short = $derived(new Map(items.map((c, i) => [c.id, cut[i]])));
  const nick = (c: FleetItem) => short.get(c.id) ?? c.name;
  const heavy = $derived(said.now.length > 4);
  const tight = $derived(said.now.length > 3);
  const caps = $derived({ now: 5, soon: heavy ? 2 : 3, watch: heavy ? 4 : 5 });
  let more = $state({ now: false, soon: false, watch: false });
  let unfolded = $state<string | null>(null);

  const to = (id: string, at: Pt | null) => {
    const target = at ? lineTarget(id, at.issue) : { path: `/c/${enc(id)}`, query: undefined };
    return href(target.path, target.query);
  };
  const names = (list: { c: FleetItem }[]) => (list.length <= 2 ? list.map((o) => nick(o.c)).join(', ') : tn('park.top.clusters', list.length, { n: list.length }));
  const nothing = $derived(!said.now.length && !said.soon.length && !said.watch.length && !said.unread.length);
  const lead = $derived(said.now.length ? 'now' : said.soon.length ? 'soon' : 'watch');
</script>

<div class="park" data-testid="fleet-points">
  {#if items.length}<h2>{t('park.side.title')}</h2>{/if}
  {#if items.length && nothing}<p class="no" data-testid="fleet-park-nothing">{t('park.advice.nothing')}</p>{/if}

  {#if said.now.length}
    {@const shown = more.now ? said.now : said.now.slice(0, caps.now)}
    <div class="gr bad" data-testid="fleet-park-act">
      <h3><i class="pt bad"></i>{t('park.side.todo')}<i>{tn('park.top.clusters', said.now.length, { n: said.now.length })}</i></h3>
      <div class="li">
        {#each shown as n, i (n.c.id)}
          <Line picto={n.point.picto} href={to(n.c.id, n.at)} name={alone ? n.c.name : nick(n.c)} title={n.c.name} sub={n.point.text} bad more={n.more} testid={lead === 'now' && i === 0 ? 'fleet-state-first' : undefined} />
        {/each}
      </div>
      {#if said.now.length > caps.now}<button type="button" class="plus" aria-expanded={more.now} onclick={() => (more.now = !more.now)}>{more.now ? t('park.side.fold') : t('park.side.more', { n: said.now.length - caps.now })} {more.now ? '▴' : '▾'}</button>{/if}
    </div>
  {/if}

  {#if said.soon.length}
    {@const shown = more.soon ? said.soon : said.soon.slice(0, caps.soon)}
    <div class="gr soon" data-testid="fleet-park-ahead">
      <h3><i class="pt soon"></i>{t('park.side.soon')}<i>{said.soon.length}</i></h3>
      <div class="li">
        {#each shown as s, i (`${s.c.id} ${s.at?.issue.id}`)}
          <Line picto={s.point.picto} href={to(s.c.id, s.at)} name={alone ? s.c.name : nick(s.c)} title={s.c.name} sub={s.point.text} testid={lead === 'soon' && i === 0 ? 'fleet-state-first' : undefined} />
        {/each}
      </div>
      {#if said.soon.length > caps.soon}<button type="button" class="plus" aria-expanded={more.soon} onclick={() => (more.soon = !more.soon)}>{more.soon ? t('park.side.fold') : t('park.side.more', { n: said.soon.length - caps.soon })} {more.soon ? '▴' : '▾'}</button>{/if}
    </div>
  {/if}

  {#if said.watch.length}
    {@const shown = more.watch ? said.watch : said.watch.slice(0, caps.watch)}
    <div class="gr warn" data-testid="fleet-park-watch">
      <h3><i class="pt warn"></i>{t('park.side.watch')}<i>{tn('park.side.subjects', said.watch.length, { n: said.watch.length })}</i></h3>
      <div class="li">
        {#each shown as g, i (g.key)}
          {@const small = [alone ? '' : names(g.on), g.critical ? t('park.points.critical') : ''].filter(Boolean).join(', ')}
          {@const first = lead === 'watch' && i === 0 ? 'fleet-state-first' : undefined}
          {#if g.on.length === 1}
            <Line picto={g.picto} href={to(g.on[0].c.id, g.on[0].at)} label={g.name} title={g.text} sub={small} testid={first} />
          {:else}
            <Line picto={g.picto} label={g.name} title={g.text} sub={small} expanded={unfolded === g.key} go={unfolded === g.key ? '▴' : '▾'} testid={first} onclick={() => (unfolded = unfolded === g.key ? null : g.key)} />
            {#if unfolded === g.key}
              <div class="sous">{#each g.on as o (o.c.id)}<a href={to(o.c.id, o.at)} title={o.c.name}>{nick(o.c)} ↗</a>{/each}</div>
            {/if}
          {/if}
        {/each}
      </div>
      {#if said.watch.length > caps.watch}<button type="button" class="plus" aria-expanded={more.watch} onclick={() => (more.watch = !more.watch)}>{more.watch ? t('park.side.fold') : tn('park.side.others', said.watch.length - caps.watch, { n: said.watch.length - caps.watch })} {more.watch ? '▴' : '▾'}</button>{/if}
    </div>
  {/if}

  {#each said.unread as c (c.id)}<p class="no" data-testid={`fleet-park-unread-${c.id}`}>{t('park.advice.unread', { cluster: c.name })}</p>{/each}
  <!-- The mark comes from the list of the server, which stops at its first lines; the points themselves are all there. Said to who uses the mark. -->
  {#if actions.total > actions.items.length && actions.items.some((a) => a.critical)}<p class="no" data-testid="fleet-park-cut">{tn('park.side.cut', actions.items.length, { n: count(actions.items.length), total: count(actions.total) })}</p>{/if}
</div>

<style>
  h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
    font-weight: 600;
  }
  .gr {
    margin: 0 0 var(--s3);
  }
  h3 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s1);
    font-size: var(--t2);
    font-weight: 600;
  }
  h3 > i:last-child {
    margin-left: auto;
    font-style: normal;
    font-weight: 400;
    color: var(--muted);
  }
  .pt {
    flex: none;
    width: 9px;
    height: 9px;
    border-radius: 50%;
    background: var(--warn);
  }
  .pt.bad {
    background: var(--bad);
  }
  .pt.soon {
    background: repeating-linear-gradient(135deg, var(--up-ink) 0 2px, color-mix(in srgb, var(--up-ink) 25%, var(--surface)) 2px 4px);
  }
  .li {
    position: relative;
    padding-left: var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    overflow: hidden;
  }
  .li::before {
    content: '';
    position: absolute;
    inset: 0 auto 0 0;
    width: 3px;
    background: var(--warn);
  }
  .bad .li::before {
    background: var(--bad);
  }
  .soon .li::before {
    background: repeating-linear-gradient(135deg, var(--up-ink) 0 2px, color-mix(in srgb, var(--up-ink) 25%, var(--surface)) 2px 4px);
  }
  .sous {
    padding: 0 var(--s2) var(--s2) var(--s5);
    font-size: var(--t2);
    border-top: 0;
  }
  .sous a {
    display: inline-block;
    margin-right: var(--s2);
    color: var(--accent);
    text-decoration: none;
  }
  .plus {
    margin: var(--s1) 0 0;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    color: var(--accent);
    font-size: var(--t2);
    cursor: pointer;
  }
  .no {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
    line-height: 16px;
    color: var(--muted);
  }
</style>
