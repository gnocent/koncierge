<script lang="ts">
  // The right column of the Clean-up screen: the object chosen and what would be lost, then what is ticked and the preparation of its
  // deletion. It only shows: the page holds the choice, the ticks and the sending. Preparing deletes nothing.
  import { closed, closedWhy } from '../../lib/actions';
  import { askedWord, type Held } from '../../pages/cleanup/send';
  import { bytes, fullDate, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { pickedItems, pickedTotal, type Menage, type Outcome, type Picked } from '../../lib/menage';
  import { enc, href } from '../../lib/router.svelte';
  import { pickedAcls, tickHint, why, type Dropped, type FamilyLine, type Item } from '../../pages/cleanup/gates';
  import type { Sent } from '../../pages/cleanup/send';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import See from '../frame/See.svelte';
  import Around from '../frame/Around.svelte';
  import ObjectDetail from '../group/draw/ObjectDetail.svelte';

  interface Props {
    cluster: string;
    m: Menage;
    chosen?: Item;
    /** A family of a crowd, when no object is opened: `ready` are the keys its button ticks. */
    family?: { line: FamilyLine; name: string; ready: string[]; onprepare: () => void; onsee: () => void };
    listed: Item[];
    /** The person may change the security of this cluster: without it no rule is ticked. */
    security: boolean;
    selected: ReadonlySet<string>;
    /** A request was made for them: not offered again. */
    asked: ReadonlyMap<string, Held>;
    sent: Sent;
    /** What lost its tick at a reading. */
    lost: Dropped[];
    /** Why the reading shown cannot be acted on. */
    stale?: string;
    onuncheck: (key: string) => void;
    onsend: (items: Picked[], reasonOf: (i: Picked) => string) => void;
    onclose: () => void;
  }
  let { cluster, m, chosen, family, listed, security, asked, selected, sent, lost, stale, onuncheck, onsend, onclose }: Props = $props();
  const items = $derived([...pickedItems(m, selected), ...pickedAcls(listed, selected)]);
  const total = $derived(pickedTotal(items));
  const shut = $derived(closed(cluster, undefined));
  const parts = (n: number) => tn('menage.partitions', n, { n: num(n) });
  const reasonText = (i: Picked) => t(`menage.reason.${i.reason}` as 'menage.reason.idle');
  const askReason = (i: Picked) => t('menage.sel.reason', { reason: reasonText(i) });
  const busy = $derived(sent.busy);
  const results = $derived(sent.results);
  // A result whose object is no longer ticked keeps its line: it is the only trace of what was asked.
  const gone = $derived(results.filter((o) => !items.some((i) => i.key === o.item.key)));
  const outcomeOf = (key: string) => results.find((o) => o.item.key === key);
  const rights = (principal: string) => href(`/c/${enc(cluster)}/security`, { open: `p:${principal}` });
  const pageOf = (i: Picked) => (i.acl ? rights(i.acl.principal) : href(`/c/${enc(cluster)}/${i.kind === 'topic' ? 't' : 'g'}/${enc(i.name)}`));
  const linkWords = (i: Picked) => t(i.kind === 'topic' ? 'menage.sel.topic' : i.kind === 'group' ? 'menage.sel.group' : 'cls.pick.rights');
  const account = (p: string) => p.replace(/^User:/, '');
  const nameOf = (i: Picked) => (i.acl ? `${account(i.acl.principal)} · ${i.acl.operation} ${i.acl.name}${i.acl.pattern === 'prefixed' ? '*' : ''}` : i.name);
  const said = (d: Dropped) => {
    const w = d.gate ? why(d.gate) : undefined;
    const cause = w ? t(w.key as 'cls.why.held', w.vars) : '';
    if (d.why === 'gone') return t('cls.pick.dropped.gone', { name: d.name });
    if (d.why === 'unknown') return t('cls.pick.dropped.unknown', { name: d.name, why: cause });
    return cause ? t('cls.pick.dropped.why', { name: d.name, why: cause }) : t('cls.pick.dropped.useful', { name: d.name });
  };

  // --- the object chosen -------------------------------------------------------------------------------
  const detail = $derived.by(() => {
    if (!chosen) return undefined;
    const c = chosen.object;
    const last = c.since ? fullDate(Date.parse(c.since)) : c.since_at_least_days === undefined ? t('cls.pick.unknown') : t('cls.pick.none.days', { n: num(c.since_at_least_days) });
    const rows: { label: string; value: string; tone?: 'warn'; whole?: boolean }[] = [];
    for (const g of chosen.gates) {
      if (g.state !== 'held' && g.state !== 'unknown') continue;
      const w = why(g.gate);
      rows.push({ label: t(`cls.draw.gate.${g.name}`), value: t(w.key as 'cls.why.held', w.vars), tone: 'warn', whole: true });
    }
    if (c.acl) {
      rows.push({ label: t('cls.pick.acl.account'), value: account(c.acl.principal), whole: true });
      rows.push({ label: t('cls.pick.acl.right'), value: `${c.acl.permission} ${c.acl.operation}` });
      rows.push({ label: t('cls.pick.acl.resource'), value: `${c.acl.name}${c.acl.pattern === 'prefixed' ? '*' : ''}`, whole: true });
      rows.push({ label: t('cls.pick.acl.host'), value: c.acl.host });
      rows.push({ label: t('cls.pick.acl.deleted'), value: last });
    } else if (c.kind === 'topic') {
      rows.push({ label: t('cls.pick.messages'), value: c.messages === undefined ? t('cls.pick.unread') : num(c.messages) });
      rows.push({ label: t('cls.pick.written'), value: last });
      // Without a last reader, « none » is only true when the reading of the readers passed.
      rows.push({ label: t('cls.pick.reader'), value: c.last_reader?.group ?? (c.gates?.read?.state === 'passed' ? t('cls.pick.reader.none') : t('cls.pick.unknown')), whole: true });
      rows.push({ label: t('cls.pick.partitions'), value: num(c.partitions) });
      rows.push({ label: t('cls.pick.size'), value: c.bytes === undefined ? t('cls.pick.unread') : bytes(c.bytes) });
    } else {
      rows.push({ label: t('cls.pick.seen'), value: last });
      rows.push({ label: t('cls.pick.partitions'), value: num(c.partitions) });
      const erased = m.groups.find((g) => g.name === c.name)?.offsetsErasedAt;
      if (erased !== undefined) rows.push({ label: t('cls.pick.erased'), value: fullDate(erased) });
    }
    return {
      icon: c.kind === 'topic' ? ('cylinder' as const) : c.kind === 'group' ? ('people' as const) : ('lock' as const),
      title: c.acl ? account(c.acl.principal) : c.name,
      sub: c.kind === 'topic' ? t('cls.pick.lost') : t('cls.pick.known'),
      rows,
    };
  });
  // A topic or a consumer group has the box of its links.
  const boxed = $derived(chosen && !chosen.object.acl && (chosen.object.kind === 'topic' || chosen.object.kind === 'group') ? ({ kind: chosen.object.kind, name: chosen.object.name } as const) : undefined);
  const links = $derived.by(() => {
    if (!chosen) return [];
    const c = chosen.object;
    const held = asked.get(chosen.key);
    const request = !held ? [] : [{ name: t(askedWord(held), { id: held.id }), href: href(`/c/${enc(cluster)}/approvals`, { approval: held.id }), testid: 'menage-chosen-request' }];
    if (c.acl) return [...request, { href: rights(c.acl.principal), more: t('xway.ofAccount'), testid: 'menage-chosen-link' }];
    return request;
  });
  // Ticks and shows the list: the sending is a second click. A held object has no action.
  const actions = $derived(
    chosen?.ready && !selected.has(chosen.key) && !asked.has(chosen.key) && !busy && !stale
      ? [{ text: t('cls.pick.prepare'), onclick: () => onuncheck(chosen!.key), shut: chosen!.object.kind === 'acl' && !security ? t('cls.pick.acl.shut') : shut ? closedWhy(shut) : undefined, danger: true, testid: 'menage-chosen-prepare' }]
      : [],
  );
  const fam = $derived.by(() => {
    if (!family) return undefined;
    const l = family.line;
    const rows = [
      { label: t('cls.fam.count'), value: num(l.count) },
      { label: t('cls.fam.ready'), value: num(l.ready) },
      ...(['read', 'written', 'used'] as const).map((g, i) => ({ label: t(`cls.fam.${g}`), value: num(l.held[i]) })),
      { label: t('cls.fam.size'), value: l.kind === 'topic' && l.ready_bytes > 0 ? bytes(l.ready_bytes) : '–' },
    ];
    const n = family.ready.length;
    const left = family.ready.some((k) => !selected.has(k));
    return {
      icon: l.kind === 'topic' ? ('cylinder' as const) : l.kind === 'group' ? ('people' as const) : ('lock' as const),
      rows,
      actions: [
        { text: tn('cls.fam.see', l.count, { n: num(l.count) }), onclick: family.onsee, testid: 'menage-family-see' },
        // It ticks and shows the list: the sending stays a second click.
        ...(n && left && !busy && !stale ? [{ text: tn('cls.pick.send', n, { n: num(n) }), onclick: family.onprepare, shut: shut ? closedWhy(shut) : undefined, danger: true, testid: 'menage-family-prepare' }] : []),
      ],
    };
  });
  const reader = $derived.by(() => {
    const g = chosen?.ready ? chosen.object.last_reader?.group : undefined;
    const i = g === undefined ? undefined : listed.find((x) => x.key === `group:${g}`);
    return i?.ready && !selected.has(i.key) && !asked.has(i.key) ? i : undefined;
  });
</script>

{#snippet result(o: Outcome)}
  <div class="res {o.state}" data-testid="menage-selection-result" data-state={o.state}>
    {#if o.state === 'created'}
      <span>{t('menage.sel.result.created', { id: o.id })}</span>
      <See href={href(`/c/${enc(cluster)}/approvals`, { approval: o.id })} testid="menage-selection-request" />
    {:else if o.state === 'notRequired'}
      <span>{t('menage.sel.result.notRequired')}</span>
      <See href={pageOf(o.item)} testid="menage-selection-direct" />
    {:else}
      <span>{t('menage.sel.result.refused', { why: o.message })}</span>
    {/if}
  </div>
{/snippet}

<aside class="sel" data-testid="menage-selection" aria-label={t('menage.sel.title')}>
  {#if detail}
    <div class="chosen" data-testid="menage-chosen" data-name={chosen!.object.name}>
      {#snippet box()}<Around {cluster} target={boxed!} keep={href} at={undefined} testids={{ selfTestid: 'menage-chosen-link', messagesTestid: 'menage-chosen-messages' }} />{/snippet}
      <ObjectDetail icon={detail.icon} title={detail.title} sub={detail.sub} rows={detail.rows} {links} {actions} around={boxed ? box : undefined}>
        {#snippet below()}
          {#if actions.length}<p class="fin" data-testid="menage-chosen-note">{t('cls.pick.note')}</p>{/if}
          {#if reader && !busy}
            <button type="button" data-testid="menage-chosen-reader" onclick={() => onuncheck(reader!.key)}>{t('cls.pick.also', { name: reader.object.name })}</button>
          {/if}
        {/snippet}
      </ObjectDetail>
    </div>
  {/if}

  {#if fam && !detail}
    <div class="chosen" data-testid="menage-family-detail">
      <ObjectDetail icon={fam.icon} title={family!.name} rows={fam.rows} links={[]} actions={fam.actions} />
    </div>
  {/if}

  {#each lost as d (d.key)}
    <p class="av" role="status" data-testid="menage-selection-dropped" data-why={d.why}><CurveIcon name="caution" size={13} /><span>{said(d)}</span></p>
  {/each}

  <!-- With an object shown and nothing ticked, the column stops at the object. -->
  {#if items.length || results.length || !(detail || fam)}
    <div class="head"><b>{t('menage.sel.title')}</b><span data-testid="menage-selection-count">{tn('menage.sel.count', items.length, { n: num(items.length) })}</span></div>
  {/if}

  {#if !items.length && !results.length && !detail && !fam}
    <p class="muted empty" data-testid="menage-selection-empty">{t(tickHint(listed, security, asked, m.state === 'tooShort'))}</p>
  {/if}

  {#each items as i (i.key)}
    {@const color = i.kind === 'group' ? 'nomembers' : ({ never_written: 'never', empty: 'empty', idle: 'idle', no_reader: 'noreader', no_members: 'nomembers', topic_deleted: 'nomembers' } as const)[i.reason]}
    <div class="it" style="--c: var(--mg-{color})" data-testid="menage-selection-item" data-name={i.name}>
      <div class="l1">
        <button type="button" class="un" aria-label={t('menage.sel.uncheck', { name: nameOf(i) })} title={t('menage.sel.uncheck', { name: nameOf(i) })} disabled={busy} data-testid="menage-selection-uncheck" onclick={() => onuncheck(i.key)}>
          <svg viewBox="0 0 14 14" aria-hidden="true"><use href="#mg-i-coche" /></svg>
        </button>
        <span class="nom" data-testid="menage-selection-name">{nameOf(i)}</span>
        <See href={pageOf(i)} testid="menage-selection-link-{i.kind}" />
      </div>
      <div class="ph">
        {reasonText(i)}{#if i.kind === 'topic'} · {i.bytes === undefined ? t('menage.sel.unreadSize', { partitions: parts(i.partitions ?? 0) }) : t('menage.sel.size', { size: bytes(i.bytes), partitions: parts(i.partitions ?? 0) })}{/if}
        {#if i.kind === 'group' && i.offsetsErasedAt !== undefined} · {t('menage.sel.erased', { date: fullDate(i.offsetsErasedAt) })}{/if}
      </div>
      {#if outcomeOf(i.key)}{@render result(outcomeOf(i.key)!)}{/if}
    </div>
  {/each}

  {#each gone as o (o.item.key)}
    <div class="it done" data-testid="menage-selection-sent" data-name={o.item.name}>
      <div class="l1"><span class="nom">{nameOf(o.item)}</span></div>
      {@render result(o)}
    </div>
  {/each}

  {#if items.length}
    <div class="tot" data-testid="menage-selection-total">
      <span>{t('menage.sel.total')}</span>
      <b data-testid="menage-selection-bytes">{bytes(total.bytes)}</b>{#if total.unread > 0} <small>{t('menage.sel.totalUnread', { n: num(total.unread) })}</small>{/if}<br />
      {t('menage.sel.totalDetail', { partitions: parts(total.partitions), topics: tn('menage.sel.topics', total.topics, { n: num(total.topics) }), groups: tn('menage.sel.groups', total.groups, { n: num(total.groups) }) })}{#if total.acls}, {tn('cls.draw.acls', total.acls, { n: num(total.acls) })}{/if}
    </div>
    {#if shut}
      <p class="muted" data-testid="menage-selection-closed">{closedWhy(shut)}</p>
    {:else}
      <button type="button" class="go" disabled={busy || !!stale} data-testid="menage-prepare" onclick={() => onsend(items, askReason)}>{busy ? t('menage.sel.sending') : tn('cls.pick.send', items.length, { n: num(items.length) })}</button>
      {#if stale}<div class="fin" data-testid="menage-stale">{stale}</div>{/if}
    {/if}
    <div class="fin" data-testid="menage-selection-note">{t('cls.pick.note')}</div>
  {:else if stale}
    <div class="fin" data-testid="menage-stale">{stale}</div>
  {/if}
  {#if results.length && !busy}
    <button type="button" data-testid="menage-close" onclick={onclose}>{t('menage.sel.close')}</button>
  {/if}
</aside>

<style>
  .chosen {
    padding-bottom: var(--s2);
    border-bottom: 1px solid var(--border);
  }
  p.av {
    margin: 0;
  }
  .sel {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    font-size: var(--t2);
    color: var(--text);
  }
  .head span {
    font-size: var(--t1);
    color: var(--muted);
  }
  .empty {
    margin: 0;
    font-size: var(--t1);
    line-height: 1.35;
  }
  .it {
    --c: var(--mute);
    min-width: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-left: 3px solid var(--c);
    border-radius: var(--r1);
    background: linear-gradient(90deg, color-mix(in srgb, var(--c) 13%, transparent), transparent 70%);
  }
  .l1 {
    display: flex;
    align-items: flex-start;
    gap: var(--s1);
    min-width: 0;
  }
  .un {
    flex: none;
    width: 20px;
    height: 20px;
    padding: 0;
    border: 0;
    background: none;
    cursor: pointer;
  }
  .un svg {
    width: 14px;
    height: 14px;
  }
  .nom {
    flex: 1;
    min-width: 0;
    font-size: var(--t1);
    font-weight: 600;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .vers {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    flex: none;
    font-size: var(--t1);
  }
  .ph {
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--muted);
  }
  .av {
    display: flex;
    align-items: flex-start;
    gap: var(--s1);
    margin-top: var(--s1);
    padding: var(--s1);
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--warn-ink);
    border: 1px dashed var(--warn);
    border-radius: var(--r1);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 16%, transparent) 0 4px, transparent 4px 8px);
  }
  .res {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin-top: var(--s1);
    font-size: var(--t1);
    line-height: 1.3;
  }
  .res.refused,
  .res.notRequired {
    color: var(--warn-ink);
  }
  .tot {
    margin-top: var(--s1);
    padding-top: var(--s1);
    border-top: 1px solid var(--border);
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--muted);
  }
  .tot b {
    font-size: var(--t3);
    color: var(--text);
  }
  .go {
    padding: var(--s1) var(--s2);
    font-weight: 600;
    color: var(--surface);
    border: 1px solid var(--accent);
    border-radius: var(--r1);
    background: linear-gradient(180deg, color-mix(in srgb, var(--accent) 80%, var(--surface)), var(--accent));
    cursor: pointer;
  }
  .go:disabled {
    opacity: 0.55;
    cursor: default;
  }
  .fin {
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--muted);
  }
</style>
