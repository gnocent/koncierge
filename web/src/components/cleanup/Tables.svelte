<script lang="ts">
  // The table of the Clean-up screen: in a crowd the families first, then one line per object with its three checks.
  import { bytes, fullDate, num } from '../../lib/format';
  import { askedWord, type Held } from '../../pages/cleanup/send';
  import { t, tn, type Key } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import Broken from '../frame/Broken.svelte';
  import { GATES, lastSign, tickable, why, type FamilyLine, type Gate, type Item } from '../../pages/cleanup/gates';

  interface Props {
    cluster: string;
    items: Item[];
    families: FamilyLine[];
    chosenFamily?: string;
    readAt: number;
    selected: ReadonlySet<string>;
    /** The number of the request that already waits for an object. */
    asked: ReadonlyMap<string, Held>;
    security: boolean;
    ontoggle: (key: string) => void;
    onchoose: (key: string) => void;
    onfamily: (key: string) => void;
  }
  let { cluster, items, families, chosenFamily, readAt, selected, asked, security, ontoggle, onchoose, onfamily }: Props = $props();

  type Col = 'name' | 'since' | 'partitions' | 'size';
  let col = $state<Col>('size');
  let dir = $state<1 | -1>(-1);
  const value = (i: Item, c: Col): string | number => (c === 'name' ? i.object.name : c === 'since' ? (lastSign(i.object, readAt).at ?? Infinity) : c === 'partitions' ? i.object.partitions : (i.object.bytes ?? -1));
  const rows = $derived(
    [...items].sort((a, b) => {
      const [x, y] = [value(a, col), value(b, col)];
      return dir * (typeof x === 'string' ? x.localeCompare(y as string) : x === y ? 0 : x < (y as number) ? -1 : 1) || a.key.localeCompare(b.key);
    }),
  );
  function sort(c: Col) {
    if (col === c) dir = dir === 1 ? -1 : 1;
    else [col, dir] = [c, 1];
  }
  const head: { id: Col; key: Key }[] = [
    { id: 'since', key: 'menage.tb.since' },
    { id: 'partitions', key: 'menage.tb.partitions' },
    { id: 'size', key: 'menage.tb.size' },
  ];
  const cause = (g: Gate) => {
    const w = why(g.gate);
    return t(w.key as 'cls.why.held', w.vars);
  };
  function since(i: Item): string {
    const s = lastSign(i.object, readAt);
    if (s.at === undefined) return t('cls.pick.unknown');
    return s.atLeast ? t('menage.since.atLeast', { n: Math.floor((readAt - s.at) / 86_400_000) }) : fullDate(s.at);
  }
  const account = (i: Item) => (i.object.acl ? i.object.acl.principal.replace(/^User:/, '') : i.object.name);
  const label = (i: Item) => (i.object.acl ? `${account(i)} · ${i.object.acl.operation} ${i.object.acl.name}${i.object.acl.pattern === 'prefixed' ? '*' : ''}` : i.object.name);
  const page = (i: Item) => (i.object.acl ? href(`/c/${enc(cluster)}/security`, { open: `p:${i.object.acl.principal}` }) : href(`/c/${enc(cluster)}/${i.object.kind === 'topic' ? 't' : 'g'}/${enc(i.object.name)}`));
  const familyName = (l: FamilyLine) => (l.folded > 1 ? tn('cls.fam.other', l.folded, { n: num(l.folded) }) : l.name || t('cls.fam.none'));
</script>

{#if families.length}
  <div class="tabw" data-testid="menage-family-table">
    <table class="data" aria-label={t('cls.fam.title')}>
      <thead>
        <tr><th>{t('cls.fam.name')}</th><th class="num">{t('cls.fam.count')}</th><th class="num">{t('cls.fam.read')}</th><th class="num">{t('cls.fam.written')}</th><th class="num">{t('cls.fam.used')}</th><th class="num">{t('cls.fam.ready')}</th><th class="num">{t('cls.fam.size')}</th></tr>
      </thead>
      <tbody>
        {#each families as l (l.key)}
          <tr class:on={chosenFamily === l.key}>
            <td class="nom">{t(`cls.draw.kind.${l.kind}`)} · <button type="button" class="plain" onclick={() => onfamily(l.key)}>{familyName(l)}</button></td>
            <td class="num">{num(l.count)}</td>
            {#each l.held as h, i (i)}<td class="num" class:warn={h > 0}>{h ? `! ${num(h)}` : '✓'}</td>{/each}
            <td class="num">{num(l.ready)}</td>
            <td class="num">{l.kind === 'topic' && l.ready_bytes > 0 ? bytes(l.ready_bytes) : '–'}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<div class="tabw" data-testid="menage-table" data-table>
  <table class="data" aria-label={t('menage.tb.label')}>
    <thead>
      <tr>
        <th class="chk"><span class="sr">{t('menage.tb.check')}</span></th>
        <th aria-sort={col === 'name' ? (dir === 1 ? 'ascending' : 'descending') : undefined}><button type="button" class="plain" onclick={() => sort('name')} data-testid="menage-table-sort-name">{t('menage.tb.name')}{col === 'name' ? (dir === 1 ? '\u00a0↑' : '\u00a0↓') : ''}</button></th>
        {#each GATES as g (g)}<th>{t(`cls.draw.gate.${g}`)}</th>{/each}
        {#each head as h (h.id)}
          <th class={h.id} class:num={h.id !== 'since'} aria-sort={col === h.id ? (dir === 1 ? 'ascending' : 'descending') : undefined}><button type="button" class="plain" onclick={() => sort(h.id)} data-testid="menage-table-sort-{h.id}">{t(h.key)}{col === h.id ? (dir === 1 ? '\u00a0↑' : '\u00a0↓') : ''}</button></th>
        {/each}
        <th class="links">{t('menage.tb.links')}</th>
      </tr>
    </thead>
    <tbody>
      {#each rows as i (i.key)}
        {@const on = selected.has(i.key)}
        {@const request = asked.get(i.key)}
        <tr class:on data-testid="menage-table-row" data-name={i.object.name} data-kind={i.object.kind} data-reason={i.object.reason} data-checked={on}>
          <td class="chk">
            {#if request !== undefined}<input type="checkbox" disabled aria-label={`${label(i)} : ${t(askedWord(request), { id: request.id })}`} data-testid="menage-table-asked" />
            {:else if tickable(i, security)}<input type="checkbox" checked={on} aria-label={t('menage.map.pick', { name: label(i) })} data-testid="menage-table-pick" onclick={(e) => (e.preventDefault(), ontoggle(i.key))} />{/if}
          </td>
          <td class="nom">
            <span class="obj"><CurveIcon name={i.object.kind === 'topic' ? 'cylinder' : i.object.kind === 'group' ? 'people' : 'lock'} size={16} /><button type="button" class="plain" data-testid="menage-table-name" onclick={() => onchoose(i.key)}><Broken text={label(i)} /></button></span>
            {#if request !== undefined}<a class="asked" href={href(`/c/${enc(cluster)}/approvals`, { approval: request.id })} data-testid="menage-table-request">{t(askedWord(request), { id: request.id })} ↗</a>{/if}
            {#if i.ready && i.object.reason}<small class="muted" data-testid="menage-table-reason">{t(`menage.reason.${i.object.reason}` as Key)}</small>{/if}
          </td>
          {#each i.gates as g (g.name)}
            <td class:warn={g.state === 'held' || g.state === 'unknown'}>{g.state === 'passed' ? '✓' : g.state === 'none' ? '' : `! ${cause(g)}`}</td>
          {/each}
          <td class="since" data-testid="menage-table-since">{since(i)}</td>
          <td class="num partitions" data-testid="menage-table-partitions">{i.object.kind === 'acl' ? '–' : num(i.object.partitions)}</td>
          <td class="num" data-testid="menage-table-size">{i.object.kind !== 'topic' ? '–' : i.object.bytes === undefined ? t('menage.map.unreadItem') : bytes(i.object.bytes)}</td>
          <td class="links"><a href={page(i)} data-testid="menage-table-link-{i.object.kind}">{i.object.acl ? t('cls.pick.rights') : t(i.object.kind === 'topic' ? 'menage.sel.topic' : 'menage.sel.group')} ↗</a></td>
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .tabw {
    overflow-x: auto;
    margin-bottom: var(--s2);
  }
  th,
  td {
    padding: var(--s1) var(--s2);
    font-size: var(--t2);
    vertical-align: middle;
  }
  /* The heads of the other tables. */
  table.data thead th,
  table.data thead .plain {
    font-weight: 500;
    font-size: var(--t2);
    letter-spacing: 0;
  }
  .obj {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .plain {
    all: unset;
    cursor: pointer;
    font-weight: 600;
  }
  .plain:focus-visible {
    outline: 2px solid var(--accent);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .asked {
    display: block;
    font-size: var(--t1);
  }
  .nom small {
    display: block;
    font-size: var(--t1);
  }
  .nom {
    min-width: 12rem;
    overflow-wrap: anywhere;
  }
  .num {
    text-align: right;
    white-space: nowrap;
  }
  .links a {
    white-space: nowrap;
  }
  .warn {
    color: var(--warn-ink);
  }
  /* A phone keeps the name, its checks and its size: the rest is in the detail of the name. */
  @media (max-width: 700px) {
    .since,
    .partitions,
    .links {
      display: none;
    }
    .nom {
      min-width: 7rem;
    }
    th,
    td {
      padding: var(--s1);
      font-size: var(--t1);
    }
  }
</style>
