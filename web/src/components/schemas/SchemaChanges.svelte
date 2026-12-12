<script lang="ts">
  // What changed in the content between two versions of a subject, field by field, then what each change means for the levels of
  // compatibility: for Avro only, from the rules of its specification; for Protobuf and JSON Schema the changes are listed and the
  // registry decides ("Tester"). The reading is Koncierge's, the registry has the last word. The texts come from its memory of the
  // texts (the one place where the registry is asked when the page is drawn); with none of them and the registry down, it says so.
  import Icon from '../Icon.svelte';
  import { api, type SchemaDiffOut, type SchemaDiffChange } from '../../lib/api';
  import { t, tk, type Key } from '../../lib/i18n';

  let { cluster, subject, from, to, level, ontest }: { cluster: string; subject: string; from: number; to: number; level: string; ontest: () => void } = $props();

  let res = $state.raw<SchemaDiffOut | null>(null);
  let failed = $state(false);
  $effect(() => {
    const [c, s, f, v] = [cluster, subject, from, to];
    res = null;
    failed = false;
    const ctrl = new AbortController();
    api
      .schemaDiff(c, s, f, v, ctrl.signal)
      .then((r) => {
        if (!ctrl.signal.aborted) res = r;
      })
      .catch(() => {
        if (!ctrl.signal.aborted) failed = true;
      });
    return () => ctrl.abort();
  });
  const mine = $derived(res && res.subject === subject && res.from === from && res.to === to ? res : null);

  const breaks = (path: string, dir: 'backward' | 'forward') => (mine?.verdict?.breaks ?? []).some((b) => b.path === path && b.why.startsWith(`${dir}:`));
  const sign = (c: SchemaDiffChange) => (c.kind === 'field_added' ? '+' : c.kind === 'field_removed' ? '−' : '~');
  const said = (c: SchemaDiffChange) => t(`sreg.diff.kind.${c.kind}` as Key, { path: c.path, old: c.old ?? '', new: c.new ?? '' }).replace(/ : $/, '');
  const why = (code: string) => tk(`sreg.diff.why.${code.split(':')[1]}`, {}, '');
  const flag = $derived(level.startsWith('BACKWARD') ? 'backward' : level.startsWith('FORWARD') ? 'forward' : level.startsWith('FULL') ? 'full' : '');
  const holds = $derived(!!mine?.verdict && (flag === 'backward' ? mine.verdict.backward : flag === 'forward' ? mine.verdict.forward : mine.verdict.full));
  const unmatched = $derived((mine?.verdict?.breaks ?? []).filter((b) => !(mine?.changes ?? []).some((c) => c.path === b.path)));
</script>

<div class="sem" data-testid="schema-changes" data-judged={mine?.judged ?? ''}>
  {#if failed}
    <p class="muted" data-testid="schema-changes-failed">{t('sreg.diff.failed')}</p>
  {:else if !mine}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if !mine.comparable}
    <p class="muted" data-testid="schema-changes-unreadable">{t(mine.reason === 'format' ? 'sreg.diff.format' : 'sreg.diff.unreadable')}</p>
  {:else}
    <p class="head small muted" data-testid="schema-changes-summary">
      {t('sreg.diff.fields', { old: mine.fields_old ?? 0, new: mine.fields_new ?? 0 })} · {t('sreg.diff.counts', { added: mine.summary?.added ?? 0, removed: mine.summary?.removed ?? 0, changed: mine.summary?.changed ?? 0 })}
    </p>
    {#if !mine.changes?.length}
      <p class="muted" data-testid="schema-changes-none">{t('sreg.diff.none')}</p>
    {/if}
    <ul>
      {#each mine.changes ?? [] as c, i (i)}
        <li data-testid="schema-change-item" data-kind={c.kind} data-path={c.path}>
          <span class="sg" class:add={c.kind === 'field_added'} class:rem={c.kind === 'field_removed'}>{sign(c)}</span>
          <span><b class="mono">{c.path}</b> {said(c)}</span>
          <span class="lvs">
            {#if mine.judged}
              {@const b = breaks(c.path, 'backward')}
              {@const f = breaks(c.path, 'forward')}
              <span class="lv" class:ok={!b} class:no={b} data-testid="schema-level-backward">BACKWARD</span>
              <span class="lv" class:ok={!f} class:no={f} data-testid="schema-level-forward">FORWARD</span>
              <span class="lv" class:ok={!b && !f} class:no={b || f} data-testid="schema-level-full">FULL</span>
            {:else}
              <span class="lv" data-testid="schema-level-unjudged">{t('sreg.diff.unjudged')}</span>
            {/if}
          </span>
        </li>
      {/each}
    </ul>
    {#if mine.judged && mine.verdict}
      {#if unmatched.length}
        <ul class="breaks">
          {#each unmatched as b, i (i)}<li><span class="mono">{b.path}</span> · {b.why.split(':')[0]} · {why(b.why)}</li>{/each}
        </ul>
      {/if}
      <div class="verd" class:bad={!holds && level !== 'NONE'} data-testid="schema-verdict" data-holds={level === 'NONE' ? 'none' : holds}>
        <Icon name={holds || level === 'NONE' ? 'check' : 'caution'} size={16} />
        <span>
          {#if level === 'NONE'}{t('sreg.diff.verdict.none')}{:else}{t(holds ? 'sreg.diff.verdict.ok' : 'sreg.diff.verdict.bad', { level })}{/if}
          {#if mine.verdict.partial}<span class="muted">{t('sreg.diff.partial')}</span>{/if}
        </span>
        <span class="spacer"></span>
        <button type="button" class="act sm" onclick={ontest} data-testid="schema-verdict-test">{t('sreg.diff.test')}</button>
      </div>
    {:else}
      <div class="verd plain" data-testid="schema-verdict-asked">
        <Icon name="info" size={16} />
        <span>{t('sreg.diff.asked')}</span>
        <span class="spacer"></span>
        <button type="button" class="act sm" onclick={ontest} data-testid="schema-verdict-test">{t('sreg.diff.test')}</button>
      </div>
    {/if}
  {/if}
</div>

<style>
  .sem ul {
    margin: var(--s1) 0;
    padding: 0;
    list-style: none;
  }
  .sem li {
    display: grid;
    grid-template-columns: 1.2rem minmax(0, 1fr) auto;
    gap: var(--s2);
    align-items: baseline;
    padding: var(--s1) 0;
    border-bottom: 1px solid var(--border);
    font-size: var(--t1);
  }
  .sg {
    font-weight: 700;
    text-align: center;
  }
  .sg.add {
    color: var(--ok-ink);
  }
  .sg.rem {
    color: var(--bad-ink);
  }
  .lvs {
    display: inline-flex;
    gap: var(--s1);
  }
  .lv {
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .lv.ok {
    border-color: var(--ok);
    color: var(--ok-ink);
  }
  .lv.no {
    border-color: var(--bad);
    color: var(--bad-ink);
    text-decoration: line-through;
  }
  .verd {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin: var(--s2) 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--ok);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--ok) 8%, var(--surface));
    font-size: var(--t1);
  }
  .verd.bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .verd.plain {
    border-color: var(--border);
    background: var(--layer);
  }
  .small {
    font-size: var(--t1);
  }
  .head {
    margin: var(--s2) 0 0;
  }
</style>
