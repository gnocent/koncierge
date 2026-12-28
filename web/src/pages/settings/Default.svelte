<script lang="ts">
  // A section still at its default: what it is like today, what setting it would bring, and the steps to get there.
  import { onMount } from 'svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { t, tk } from '../../lib/i18n';
  import { session } from '../../lib/session.svelte';
  import { settingsApi } from '../../lib/settings';
  import { SKETCHES, signIn, type Defaulted, type Flux } from './defaults';
  import { panel } from './panel.svelte';

  let { section }: { section: Defaulted } = $props();

  const sketch = $derived(SKETCHES[section]);
  const word = (name: string) => tk(`settingsDefaults.${section}.${name}`);

  // The directory says how people sign in today, and whether the rescue door is open.
  let boot = $state.raw<{ auth?: { mode?: string; bootstrap_password?: { set?: boolean } } } | null>(null);
  onMount(async () => {
    if (section !== 'auth.ldap') return;
    try {
      boot = (await settingsApi.bootstrap()) as typeof boot;
    } catch {
      boot = null;
    }
  });
  const ldap = $derived(section === 'auth.ldap');
  const mode = $derived(boot ? signIn(boot.auth?.mode) : undefined);
  const rescue = $derived(boot?.auth?.bootstrap_password?.set);
  const byMode = (name: string) => word(ldap && (mode === 'oidc' || mode === 'none') ? `${name}.${mode}` : name);
  const today = $derived(ldap ? (mode === 'local' ? sketch.today.map((f) => ({ ...f, from: session.info?.user ?? '', to: tk(f.to) })) : []) : sketch.today.map(said));
  const then = $derived(sketch.then.map(said));
  function said(f: Flux): Flux {
    return { ...f, from: tk(f.from), to: tk(f.to) };
  }
  const facts = $derived.by(() => {
    const own = sketch.facts.map(([label, value]) => [tk(label), tk(value)]);
    if (!ldap || !mode) return own;
    return [
      [word('fact.accounts'), word(`fact.accounts.${mode}`)],
      ...(rescue === undefined ? [] : [[word('fact.rescue'), word(rescue ? 'fact.rescue.open' : 'fact.rescue.shut')]]),
      ...own,
    ];
  });
  /** The names of the file and of the variables are written apart in a sentence that quotes them between backticks. */
  const parts = (text: string) => text.split('`');

  $effect(() => {
    panel.side = side;
    panel.said = { kind: 'default', key: section };
    return () => {
      panel.side = undefined;
      panel.said = null;
    };
  });
</script>

{#snippet sign(name: string)}
  {#if name === 'flash'}
    <svg viewBox="0 0 16 16" width="30" height="30" aria-hidden="true"><path d="M9 1 3 9.200h4.400L5.800 15 12 6.600H7.600z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round" /></svg>
  {:else if name === 'round'}
    <svg viewBox="0 0 16 16" width="30" height="30" aria-hidden="true"><path d="M12.600 5.400a5.600 5.600 0 1 0 1 3.600M13 2v3.600H9.400" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
  {:else}
    <CurveIcon name={name as never} size={28} testid="settings-default-picto" />
  {/if}
{/snippet}

{#snippet scene(title: string, sub: string, lines: Flux[], later: boolean)}
  <div class="scene" class:later>
    <b class="name">{title}</b>
    <span class="muted">{sub}</span>
    <ul>
      {#each lines as l (l.from + l.to)}
        <li class={l.stop ?? ''}>
          <span class="box from"><CurveIcon name={l.picto} size={18} testid="settings-default-picto" /><b>{l.from}</b></span>
          <span class="ribbon" aria-hidden="true"></span>
          <span class="box to">{l.to}</span>
        </li>
      {/each}
    </ul>
  </div>
{/snippet}

<div class="default" data-testid="settings-default" data-default={section}>
  <p class="sub">{byMode('sub')}</p>
  <div class="scenes">
    {@render scene(word('today'), byMode('today.sub'), today, false)}
    <span class="arrow" aria-hidden="true">→</span>
    {@render scene(word('then'), word('then.sub'), then, true)}
  </div>
  <span class="muted">{t('settingsDefaults.path', { n: sketch.steps.length })}</span>
  <div class="path">
    {#each sketch.steps as s (s.id)}
      <div class="step" class:must={s.must}>
        <span class="head"><span class="n">{s.id}</span><b>{word(`step${s.id}`)}</b></span>
        {#each word(`step${s.id}.items`).split('|') as item (item)}<span class="ask">{item}</span>{/each}
        {#if s.must}<span class="try"><span class="ask">{t('settingsDefaults.try')}</span><b>{t('settingsDefaults.must')}</b></span>{/if}
      </div>
      <span class="arrow" aria-hidden="true">→</span>
    {/each}
    <div class="ends">
      {#each sketch.end as e (e.id)}
        <div class="end">
          {@render sign(e.sign)}
          <b>{tk(`settingsDefaults.end.${e.id}`)}</b>
          <span class="muted">{word(`end.${e.id}`)}</span>
        </div>
      {/each}
    </div>
  </div>
</div>

{#snippet side()}
  <div class="about" data-testid="settings-default-about">
    <h4><CurveIcon name={sketch.then[0].picto} size={18} testid="settings-default-picto" /><span>{tk(`settings.name.${section}`)}</span></h4>
    <dl>
      {#each facts as [label, value] (label)}<dt>{label}</dt><dd>{value}</dd>{/each}
    </dl>
    {#if ldap}
      <p>{#each parts(word('rescue')) as piece, i (i)}{#if i % 2}<code>{piece}</code>{:else}{piece}{/if}{/each}{#if rescue}{' '}{word('rescue.remove')}{/if}</p>
      <p>{word('opens')}</p>
    {:else if sketch.more}
      <p>{word('more')}</p>
    {/if}
  </div>
{/snippet}

<style>
  .default {
    display: grid;
    grid-template-rows: auto 1fr auto 1fr;
    gap: var(--s2);
    min-width: 0;
    container-type: inline-size;
    font-size: var(--t1);
  }
  .sub {
    margin: 0;
    color: var(--muted);
  }
  .scenes {
    display: grid;
    grid-template-columns: minmax(0, 2fr) auto minmax(0, 3fr);
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  .arrow {
    align-self: center;
    color: var(--muted);
    font-size: var(--t3);
  }
  .scene {
    display: flex;
    flex-direction: column;
    min-width: 0;
    padding: var(--s2) var(--s3) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: linear-gradient(var(--well), var(--surface) 35%, var(--surface) 80%, var(--well));
  }
  .scene.later {
    border-style: dashed;
  }
  .name {
    font-size: var(--t2);
  }
  ul {
    display: grid;
    flex: 1;
    align-content: center;
    gap: var(--s2);
    min-height: 12rem;
    margin: var(--s2) 0 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    align-items: center;
    min-width: 0;
  }
  .box {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow-wrap: anywhere;
  }
  .from {
    flex: 0 1 12rem;
  }
  .to {
    flex: 0 1 11rem;
    justify-content: center;
    font-weight: 600;
    text-align: center;
  }
  .ribbon {
    flex: 1 0 1.5rem;
    height: 13px;
    background: linear-gradient(90deg, color-mix(in srgb, var(--muted) 8%, transparent), color-mix(in srgb, var(--muted) 45%, transparent));
    border-top: 1px solid color-mix(in srgb, var(--muted) 60%, transparent);
  }
  .later .ribbon {
    opacity: 0.55;
  }
  /* What does not get there: a line that ends on its stop. */
  li.shut .ribbon,
  li.plain .ribbon {
    margin-right: var(--s2);
    border-top: 0;
    border-right: 2px solid var(--muted);
    background: linear-gradient(var(--muted), var(--muted)) center / 100% 2px no-repeat;
    opacity: 1;
  }
  li.plain .ribbon {
    background: repeating-linear-gradient(90deg, var(--muted) 0 4px, transparent 4px 8px) center / 100% 2px no-repeat;
  }
  li.shut .to,
  li.plain .to {
    border-style: dashed;
    background: none;
    color: var(--muted);
    font-weight: 400;
  }
  .path {
    display: flex;
    gap: var(--s2);
    min-width: 0;
  }
  .step,
  .end {
    min-width: 0;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
  }
  .step {
    display: flex;
    flex: 1 1 0;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2);
    background: var(--surface);
    min-height: 13rem;
  }
  .step.must {
    border-width: 2px;
  }
  .head {
    display: flex;
    gap: var(--s2);
    align-items: center;
    font-size: var(--t2);
  }
  .n {
    display: inline-grid;
    flex: none;
    place-items: center;
    width: 1.6rem;
    height: 1.6rem;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--well);
    font-size: var(--t1);
    font-weight: 700;
  }
  .ask {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .try {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-top: auto;
  }
  .try .ask {
    background: var(--well);
    color: inherit;
    font-weight: 600;
  }
  .ends {
    display: flex;
    flex: 0 1 10rem;
    flex-direction: column;
    gap: var(--s2);
    min-width: 7.5rem;
  }
  .end {
    display: flex;
    flex: 1;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--s1);
    padding: var(--s2);
    background: var(--well);
    color: var(--muted);
    text-align: center;
  }
  .end b {
    color: var(--text);
  }
  @container (max-width: 640px) {
    .scenes,
    .path {
      display: flex;
      flex-direction: column;
    }
    .arrow {
      transform: rotate(90deg);
      align-self: center;
    }
    ul,
    .step {
      min-height: 0;
    }
    /* In a column a basis of zero would be a height: each step keeps its own. */
    .step {
      flex: none;
    }
    .ends {
      flex-basis: auto;
    }
  }
  .about h4 {
    display: flex;
    gap: var(--s1);
    align-items: center;
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  .about {
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0 0 var(--s2);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
  }
</style>
