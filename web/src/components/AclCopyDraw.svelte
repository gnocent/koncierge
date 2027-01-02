<script lang="ts">
  // A copy of rights, drawn: the account it comes from, each of its ACLs in a box, the account it goes to, and a ribbon from one to the
  // other for what is written, violet to read, blue to write, hatched red for a denial. What the other account has already, and what a
  // click took out, stays dashed and goes no further. Under a form (its context), a click on a box takes the ACL out or puts it back; in
  // an approval or the journal the drawing is only read. Past fourteen ACLs, and on a narrow screen, the ribbons give way to a band of
  // colour by line.
  import { getContext } from 'svelte';
  import type { ACLCopyEntry, ACLCopyView } from '../lib/api';
  import { BOX, COPY_CONTEXT, type CopyContext, type CopyRibbon, ends, isCompact, layoutCopy, lineKind, midCut, type MoreRight, moreSaid, pickable, resourceOf } from '../lib/aclCopy';
  import { num } from '../lib/format';
  import type { Tint } from '../lib/groupDraw';
  import { t, tk, tn } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import { accountName } from '../pages/security/acl/model';
  import Mark from '../pages/security/Mark.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import DrawDefs from './group/draw/DrawDefs.svelte';
  import DrawFlow from './group/draw/DrawFlow.svelte';

  /** `stopped`: the copy is blocked by what it would write, so nothing is said of what the other account would have then. */
  let { copy, stopped = false }: { copy: ACLCopyView; stopped?: boolean } = $props();

  const ctx = getContext<CopyContext | undefined>(COPY_CONTEXT);

  const total = $derived(copy.counts);
  const at = $derived(ends(copy));
  const compact = $derived(isCompact(copy.entries.length));
  const laid = $derived(layoutCopy(copy.entries));
  const acls = (n: number) => tn('aclCopy.acls', n, { n: num(n) });
  const op = (o: string) => tk(`aclCopy.op.${o}`, {}, o);
  const words = (e: ACLCopyEntry) => (e.acl.permission === 'deny' ? t('aclCopy.deny', { op: op(e.acl.operation) }) : op(e.acl.operation));
  const note = (e: ACLCopyEntry) =>
    [
      e.acl.host === '*' ? '' : t('aclCopy.note.host', { host: e.acl.host }),
      e.state === 'held' ? t('aclCopy.note.held') : e.state === 'removed' ? t('aclCopy.note.removed') : e.acl.permission === 'deny' ? t('aclCopy.note.deny') : '',
    ]
      .filter(Boolean)
      .join(' · ');
  const TINT: Record<ReturnType<typeof lineKind>, Tint> = { read: 'read', write: 'produced', deny: 'bad', other: 'plain', held: 'plain' };

  // What the denials left out give back: « prestataire-2 would read audit.v1 », then what the sentence does not name, counted.
  const SAID = 3;
  const type = (code: string) => tk(`plan.rights.type.${code}`, {}, code);
  const denials = $derived(copy.entries.filter((e) => e.state === 'removed' && e.acl.permission === 'deny').length);
  const who = (principal: string) => (principal === 'User:*' ? t('securityAcl.everyone') : accountName(principal));
  const from = (what: string, host: string) => (host ? t('aclCopy.more.from', { what, host }) : what);
  function would(r: MoreRight): string {
    const resource = r.resources
      .slice(0, SAID)
      .map((x) => (x.count > 1 ? `${x.name} (${num(x.count)})` : x.name))
      .join(', ');
    return from(r.operation === 'Read' || r.operation === 'Write' ? t(`aclCopy.would.${r.operation}`, { resource }) : t('aclCopy.would.other', { op: op(r.operation), resource }), r.host);
  }
  const sentence = $derived.by(() => {
    const lead = tn('aclCopy.more.lead', Math.max(1, denials));
    const m = moreSaid(copy, type, SAID);
    const out: string[] = [];
    if (m) {
      const words = m.said.map(would).join(', ');
      const others = m.others.map((o) => from(t('aclCopy.more.op', { op: op(o.operation) }), o.host)).join(', ');
      const what = others ? t('aclCopy.more.also', { what: words, ops: others }) : words;
      const single = m.said.length === 1 && m.said[0].resources.length === 1;
      // Nothing is denied to a super user: no account gains more than it has.
      const key = copy.source_super ? 'aclCopy.more.super' : m.principal !== copy.to ? 'aclCopy.more.others' : single ? 'aclCopy.more.own' : 'aclCopy.more.owns';
      out.push(t(key, { lead, to: who(m.principal), what, from: who(copy.from) }));
      if (m.resources) out.push(tn('aclCopy.more.resources', m.resources, { n: num(m.resources) }));
      if (m.accounts) out.push(tn(m.principal === 'User:*' ? 'aclCopy.more.named' : 'aclCopy.more.accounts', m.accounts, { n: num(m.accounts) }));
      if (m.cut) out.push(t('aclCopy.more.cut'));
    }
    if (copy.more_unnamed) out.push(t('aclCopy.more.unnamed', { lead }));
    return out.join(' ');
  });
  const notCopied = $derived(ctx?.said() ?? '');
</script>

{#snippet box(e: ACLCopyEntry)}
  {@const full = resourceOf(e.acl, type)}
  {@const look = `box ${lineKind(e)}${e.state === 'create' ? '' : ' off'}`}
  {#if ctx && pickable(e)}
    <button
      type="button"
      class={look}
      aria-pressed={e.state === 'create'}
      aria-label={`${words(e)} ${[full, note(e)].filter(Boolean).join(', ')}. ${e.state === 'create' ? t('aclCopy.takeOut') : t('aclCopy.putBack')}`}
      onclick={() => ctx.pick(e.acl)}
      data-testid="acl-copy-line"
      data-state={e.state}
      data-operation={e.acl.operation}
      data-permission={e.acl.permission}
      data-name={e.acl.name}
    >
      {@render inside(e, full)}
    </button>
  {:else}
    <div class={look} data-testid="acl-copy-line" data-state={e.state} data-operation={e.acl.operation} data-permission={e.acl.permission} data-name={e.acl.name}>
      {@render inside(e, full)}
    </div>
  {/if}
{/snippet}

{#snippet inside(e: ACLCopyEntry, full: string)}
  <svg class="tick" width="18" height="18" viewBox="-1 -1 18 18" aria-hidden="true"><Mark x={0} y={0} state={e.state === 'create' ? 'allow' : 'none'} /></svg>
  <span class="op">{words(e)}</span>
  <span class="res" use:tip={full}>{midCut(full, 60)}</span>
  <span class="note" use:tip={note(e)}>{note(e)}</span>
{/snippet}

{#snippet end(principal: string, line: string, testid: string, into: boolean)}
  <div class="end" class:into style:min-height={compact ? undefined : `${laid.card}px`} data-testid={testid} use:tip={principal}>
    <CurveIcon name="person" size={28} />
    <strong>{midCut(who(principal), 20)}</strong>
    <span class="muted">{line}</span>
  </div>
{/snippet}

{#snippet ribbons(list: CopyRibbon[], side: 'from' | 'to')}
  <svg class="ribs" height={laid.height} viewBox="0 0 100 {laid.height}" preserveAspectRatio="none" aria-hidden="true">
    {#each list as r (r.i)}
      {@const [a, b] = side === 'from' ? [r.account, r.box] : [r.box, r.account]}
      {@const kind = lineKind(r.entry)}
      {#if kind === 'deny' && r.entry.state === 'create'}
        <path class="denied" d="M0 {a}C50 {a} 50 {b} 100 {b}" />
      {:else}
        <g class:pale={r.entry.state !== 'create'}><DrawFlow points={[{ x: 0, y: a, w: 9 }, { x: 100, y: b, w: 10 }]} tint={TINT[kind]} strong /></g>
      {/if}
    {/each}
  </svg>
{/snippet}

<div class="copy" data-testid="acl-copy">
  <DrawDefs />
  <p class="sum" data-testid="acl-copy-summary">{tn('aclCopy.toCreate', total.create, { n: num(total.create) })}{total.held ? `, ${t('aclCopy.held', { n: num(total.held) })}` : ''}</p>

  <div class="draw" class:compact>
    {@render end(copy.from, acls(at.source), 'acl-copy-end-from', false)}
    {#if compact}<span class="band" aria-hidden="true"></span>{:else}{@render ribbons(laid.from, 'from')}{/if}
    <div class="list" style:--box={`${BOX}px`} data-testid="acl-copy-list">
      {#each copy.entries as e, i (i)}{@render box(e)}{/each}
      {#if copy.entries_more}<p class="muted small rest" data-testid="acl-copy-rest">{tn('aclCopy.entriesMore', copy.entries_more, { n: num(copy.entries_more) })}</p>{/if}
    </div>
    {#if compact}<span class="band" aria-hidden="true"></span>{:else}{@render ribbons(laid.to, 'to')}{/if}
    {@render end(copy.to, stopped ? (at.before ? acls(at.before) : t('aclCopy.none')) : t('aclCopy.then', { before: acls(at.before), after: num(at.after) }), 'acl-copy-end-to', true)}
  </div>

  {#if sentence}<p class="more" data-testid="acl-copy-more">{sentence}</p>{/if}
  {#if ctx}
    <p class="muted small" data-testid="acl-copy-pick">{t('aclCopy.pick')}{notCopied ? ` ${notCopied}` : ''}</p>
  {/if}
</div>

<style>
  .copy {
    margin: var(--s2) 0;
    container-type: inline-size;
  }
  .sum {
    margin: 0 0 var(--s2);
    font-weight: 600;
  }
  .draw {
    display: grid;
    grid-template-columns: 170px minmax(3rem, 9rem) minmax(0, 1fr) minmax(3rem, 9rem) 170px;
    align-items: center;
  }
  .draw.compact {
    grid-template-columns: 170px minmax(2rem, 7rem) minmax(0, 1fr) minmax(2rem, 7rem) 170px;
  }
  .band {
    height: 1.25rem;
    background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 12%, var(--surface)), color-mix(in srgb, var(--accent) 40%, var(--surface)));
  }
  .ribs {
    display: block;
    width: 100%;
  }
  .pale {
    opacity: 0.4;
  }
  .denied {
    fill: none;
    stroke: var(--bad);
    stroke-width: 8;
    stroke-dasharray: 3 3;
    opacity: 0.5;
    vector-effect: non-scaling-stroke;
  }
  .end {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0;
    box-sizing: border-box;
    padding: var(--s2);
    text-align: center;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .end strong {
    max-width: 100%;
    overflow-wrap: anywhere;
  }
  .end.into {
    border: 2px solid var(--accent);
  }
  .list {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .compact .list {
    max-height: 22rem;
    overflow-y: auto;
    padding: var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r2);
  }
  .box {
    display: grid;
    grid-template-columns: max-content max-content minmax(6rem, 1fr) minmax(0, max-content);
    align-items: center;
    gap: var(--s2);
    width: 100%;
    height: var(--box);
    padding: 0 var(--s2);
    box-sizing: border-box;
    text-align: left;
    font-family: inherit;
    font-size: var(--t2);
    color: inherit;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
  }
  button.box {
    cursor: pointer;
  }
  button.box:hover,
  button.box:focus-visible {
    border-color: var(--accent);
  }
  .box.off {
    border-style: dashed;
    background: transparent;
  }
  .compact .box {
    border-left: 4px solid var(--border-strong);
  }
  .rest {
    text-align: center;
  }
  .compact .box.read {
    border-left-color: var(--series-2);
  }
  .compact .box.write {
    border-left-color: var(--series-1);
  }
  .compact .box.deny {
    border-left-color: var(--bad);
  }
  .tick {
    display: block;
  }
  .op {
    font-weight: 600;
    white-space: nowrap;
  }
  .box.deny .op {
    color: var(--bad-ink);
  }
  .res,
  .note {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .note {
    font-size: var(--t1);
    color: var(--muted);
  }
  .more {
    margin: var(--s2) 0 0;
    font-weight: 600;
    color: var(--warn-ink);
  }
  .small {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  @container (max-width: 760px) {
    .draw,
    .draw.compact {
      grid-template-columns: minmax(0, 1fr);
      gap: var(--s2);
    }
    .ribs,
    .band {
      display: none;
    }
    .end {
      flex-flow: row wrap;
      gap: 0 var(--s2);
      min-height: 0 !important;
    }
    .box {
      grid-template-columns: max-content max-content minmax(0, 1fr);
      height: auto;
      min-height: var(--box);
      padding: var(--s1) var(--s2);
      border-left: 4px solid var(--border-strong);
    }
    .box.read {
      border-left-color: var(--series-2);
    }
    .box.write {
      border-left-color: var(--series-1);
    }
    .box.deny {
      border-left-color: var(--bad);
    }
    .note {
      grid-column: 2 / -1;
      white-space: normal;
    }
    .note:empty {
      display: none;
    }
  }
</style>
