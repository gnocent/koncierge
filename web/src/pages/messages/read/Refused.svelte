<script lang="ts">
  // A reading that is refused: the three things reading takes and which one fails, who can lift it, and what stays visible without a right
  // to the contents: the shape that the schema gives and when the topic is written to. With `side`: the request, ready to send.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { api } from '../../../lib/api';
  import type { SchemaVersion } from '../../../lib/api/ecosystem';
  import type { TopicTimeline } from '../../../lib/api/topics';
  import type { Picto } from '../../../lib/pictos';
  import { loose } from '../../../lib/boldNames';
  import { copyText } from '../../../lib/clipboard';
  import { clusters } from '../../../lib/clusters.svelte';
  import { shortTime } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { enc, href } from '../../../lib/router.svelte';
  import { formOf } from '../produce/fields';
  import { dayOf, shapeOf } from './what';
  import { reading } from '../../../lib/readout';
  import { dayRead } from '../../../components/messages/dayRead';

  let { cluster, name, enabled, team, timeline = null, side = false }: {
    cluster: string;
    name: string;
    /** The contents are open on this cluster. */
    enabled: boolean;
    team?: string;
    timeline?: TopicTimeline | null | false;
    side?: boolean;
  } = $props();

  const label = $derived(clusters.byId(cluster)?.name ?? cluster);
  const role = $derived(t(`role.${clusters.roleOn(cluster) ?? 'reader'}`).toLowerCase());
  const may = $derived(clusters.operates(cluster) || !!clusters.byId(cluster)?.messages_readers);

  // The request names what fails: the role, or the contents that are closed.
  const request = $derived(t(enabled ? 'mread.refused.request' : 'mread.refused.requestOpen', { cluster: label, topic: name }));
  let copied = $state<boolean | null>(null);

  /** Null: not told to this account. */
  let rules = $state<number | null>(null);
  let schema = $state.raw<SchemaVersion | null>(null);
  $effect(() => {
    const [c, n] = [cluster, name];
    rules = null;
    schema = null;
    if (side) return;
    const ctrl = new AbortController();
    if (clusters.readsMasking(c))
      api
        .topicMasking(c, n, ctrl.signal)
        .then((r) => !ctrl.signal.aborted && (rules = r.rules.length))
        .catch(() => {});
    if (clusters.byId(c)?.schema_registry)
      api
        .topicSchemas(c, n, ctrl.signal)
        .then(async (r) => {
          const v = r.items.find((s) => s.role === 'value');
          if (!v || ctrl.signal.aborted) return;
          const full = await api.schemaVersion(c, v.subject, 'latest', ctrl.signal);
          if (!ctrl.signal.aborted) schema = full;
        })
        .catch(() => {});
    return () => ctrl.abort();
  });

  // The values an enum allows are part of the schema, not of any message: they are told in clear.
  const form = $derived(schema && formOf(schema.type, schema.schema));
  const choices = $derived(new Map(form && 'fields' in form ? form.fields.flatMap((f) => (f.kind === 'enum' && f.options?.length ? [[f.path, f.options.join(', ')] as const] : [])) : []));

  const checks = $derived([
    { id: 'contents', icon: 'camera', ok: enabled as boolean | null, title: t('mread.refused.contents'), sub: t(enabled ? 'mread.refused.here' : 'mread.refused.shutHere') },
    { id: 'masking', icon: 'lock', ok: rules === null ? null : true, title: t('mread.refused.masking'), sub: rules === null ? t('mread.refused.maskingUnknown') : rules ? tn('mread.refused.rules', rules) : t('mread.refused.noRule') },
    { id: 'role', icon: 'stamp', ok: may as boolean | null, title: t('mread.refused.role', { role }), sub: may ? t('mread.refused.here') : t('mread.refused.needs', { cluster: label }) },
  ] as const);
  const asks = $derived<{ icon: Picto; title: string; sub: string }[]>([
    ...(team ? [{ icon: 'people' as const, title: t('mread.refused.team', { team }), sub: t('mread.refused.owner') }] : []),
    { icon: 'stamp' as const, title: t('mread.refused.admin'), sub: t('mread.refused.gives') },
  ]);

  let width = $state(0);
  const H = 130;
  const day = $derived(timeline ? dayOf(timeline) : null);
  const shape = $derived(day && width ? shapeOf(day, width, H) : null);
  const hours = $derived.by(() => {
    if (!day || !width) return [];
    const every = 4 * 3_600_000;
    const span = day.step * day.total.length;
    const out: { x: number; at: number }[] = [];
    for (let at = Math.ceil(day.from / every) * every; at < day.from + span; at += every) {
      const x = ((at - day.from) / span) * width;
      if (x > 24 && x < width - 110) out.push({ x, at });
    }
    return out;
  });
</script>

{#if side}
  <div class="ask" data-testid="messages-request">
    <h4>{t('mread.refused.ask')}</h4>
    <p class="letter">{request}</p>
    <button type="button" class="link" onclick={async () => (copied = await copyText(loose(request)))} data-testid="messages-request-copy">{t('mread.refused.copy')}</button>
    {#if copied !== null}<p class="muted" role="status">{t(copied ? 'mread.refused.copied' : 'mread.refused.notCopied')}</p>{/if}
    <a href={href(`/c/${enc(cluster)}/t/${enc(name)}`)}>{t('mread.refused.open')}</a>
  </div>
{:else}
  <div class="refused" data-testid="messages-denied">
    <div class="checks">
      <p class="muted">{t('mread.refused.three')}</p>
      {#each checks as c (c.id)}
        <div class="box" class:fail={c.ok === false} data-testid={`messages-check-${c.id}`} data-ok={c.ok ?? 'unknown'}>
          <svg width="24" height="24" aria-hidden="true"><DrawPicto name={c.icon} x={0} y={0} size={24} /></svg>
          <span><b>{c.title}</b><small>{c.sub}</small></span>
          <i class="mark" class:ok={c.ok === true} class:no={c.ok === false} aria-hidden="true">{c.ok === null ? '?' : c.ok ? '✓' : '✗'}</i>
        </div>
      {/each}
      <p class="to"><b>{t('mread.refused.askTo')}</b></p>
      {#each asks as a (a.title)}
        <div class="box">
          <svg width="24" height="24" aria-hidden="true"><DrawPicto name={a.icon} x={0} y={0} size={24} /></svg>
          <span><b>{a.title}</b><small>{a.sub}</small></span>
        </div>
      {/each}
    </div>
    <div class="seen">
      {#if schema?.fields?.length}
        <p class="muted" data-testid="messages-shape"><b>{t('mread.refused.shape', { v: schema.version })}</b></p>
        <ul>
          {#each schema.fields.slice(0, 60) as f (f.path)}
            <li><b>{f.path}</b><span class="muted">{f.nullable ? t('mread.refused.orEmpty', { type: f.type }) : f.type}</span>{#if choices.has(f.path)}<span data-testid="messages-shape-values">{t('mread.refused.oneOf', { list: choices.get(f.path)! })}</span>{:else}<span class="hidden"><i></i><svg width="13" height="13" aria-hidden="true"><DrawPicto name="lock" x={0} y={0} size={13} /></svg></span>{/if}</li>
          {/each}
        </ul>
        {#if schema.fields.length > 60}<p class="muted">{tn('mread.refused.more', schema.fields.length - 60)}</p>{/if}
      {/if}
      <p class="muted">{t('mread.refused.written')}</p>
      <div bind:clientWidth={width}></div>
      {#if day && shape}
        <svg {width} height={H + 18} role="img" aria-label={t('mread.refused.written')} use:reading={{ n: day.total.length, x0: 0, x1: width, top: 0, bottom: H, read: dayRead(day, t('mread.panel.produced')) }}>
          <defs><linearGradient id="refused-day" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity="0.12" /><stop offset="1" stop-color="var(--series-1)" stop-opacity="0.45" /></linearGradient></defs>
          {#each shape as run (run.line)}<path d={run.area} fill="url(#refused-day)" /><path class="line" d={run.line} data-curve="produced" />{/each}
          {#each hours as h (h.at)}<text x={h.x} y={H + 14} text-anchor="middle">{shortTime(h.at)}</text>{/each}
          <text class="now" x={width} y={H + 14} text-anchor="end">{t('mread.panel.now')}</text>
        </svg>
      {:else}
        <p class="muted">{t(timeline === false ? 'mread.panel.noDay' : 'mread.panel.dayAsked')}</p>
      {/if}
    </div>
  </div>
{/if}

<style>
  .refused {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s4);
    height: 100%;
    overflow: auto;
    padding: var(--s3);
  }
  p {
    margin: 0;
  }
  .checks {
    flex: 0 1 26rem;
    min-width: 16rem;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .seen {
    flex: 1 1 24rem;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .box {
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .box svg {
    flex: none;
  }
  .box span {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .box small {
    color: var(--muted);
    font-size: var(--t2);
  }
  .box.fail {
    border: 2px solid var(--bad);
    background: color-mix(in srgb, var(--bad) 7%, var(--surface));
  }
  .fail small {
    color: var(--bad-ink);
  }
  .mark {
    width: 26px;
    height: 26px;
    flex: none;
    border: 1.6px solid var(--border-strong);
    border-radius: 50%;
    font-style: normal;
    font-weight: 700;
    line-height: 23px;
    text-align: center;
    color: var(--muted);
  }
  .mark.ok {
    border-color: var(--ok);
    color: var(--ok);
  }
  .mark.no {
    border-color: var(--bad);
    color: var(--bad);
  }
  .to {
    margin: var(--s2) 0 0 var(--s5);
  }
  .to::before {
    content: '↓ ';
    color: var(--bad);
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  li {
    display: grid;
    grid-template-columns: minmax(0, 14rem) minmax(0, 10rem) 1fr;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    overflow-wrap: anywhere;
  }
  li + li {
    border-top: 1px solid var(--border);
  }
  .hidden {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .hidden i {
    width: 8rem;
    height: 14px;
    border-radius: var(--r1);
    background: linear-gradient(90deg, var(--layer), var(--border-strong));
    opacity: 0.55;
  }
  svg {
    display: block;
    flex: none;
  }
  .line {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.5;
  }
  text {
    fill: var(--muted);
    font-size: var(--t2);
  }
  .now {
    fill: var(--text);
    font-weight: 600;
  }
  .ask {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--s2);
  }
  .letter {
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
</style>
