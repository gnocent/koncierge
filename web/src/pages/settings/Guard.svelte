<script lang="ts">
  // The approvals a version takes away, drawn: the way to Kafka with its second agreement, beside the same way without it, and what still guards.
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { t, tk } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { settingsState } from '../../lib/settingsState.svelte';
  import { removedFamilies } from './facts';

  let { weaker }: { weaker: { kind: string; detail: string }[] } = $props();

  const clusters = $derived(removedFamilies(weaker));
  // The server compares with the saved version: it is « in force » only when it does not wait.
  const overview = $derived(settingsState.overview);
  const current = $derived(!overview ? '' : overview.applied === overview.saved ? t('settings.weaker.guard.current') : t('settings.weaker.guard.version', { n: overview.saved }));
  const next = $derived(!overview ? '' : t('settings.weaker.guard.next', { n: overview.saved + 1 }));
  const PICTOS: Record<string, Picto> = { offsets: 'queue', security: 'shield' };
  const STILL = ['name', 'preview', 'journal'] as const;
</script>

{#snippet way(guarded: boolean)}
  <div class="way" class:guarded>
    <!-- Where the two ways stand one under the other, each says its version. -->
    <b class="which" class:bad={!guarded}>{guarded ? current : next}</b>
    <div class="line">
      <span class="box"><CurveIcon name="gesture" size={18} testid="settings-guard-asked" />{t('settings.weaker.guard.asked')}</span>
      <span class="pipe"></span>
      <span class="gate">{#if guarded}<CurveIcon name="stamp" size={24} testid="settings-guard-stamp" />{/if}</span>
      <span class="pipe"></span>
      <span class="box"><CurveIcon name="broker" size={18} testid="settings-guard-kafka" />Kafka</span>
    </div>
    <span class="under">{t(guarded ? 'settings.weaker.guard.second' : 'settings.weaker.guard.nobody')}</span>
  </div>
{/snippet}

{#if clusters.length}
  <div class="guard" data-testid="settings-guard">
    {#each clusters as c (c.cluster)}
      <b class="who">{c.cluster}</b>
      <div class="row heads">
        <span></span>
        <b>{current}</b>
        <b class="bad">{next}</b>
      </div>
      {#each c.families as family (family)}
        <div class="row family" data-family={family}>
          <span class="name">
            <b>{#if PICTOS[family]}<CurveIcon name={PICTOS[family]} size={22} testid="settings-guard-family" />{/if}{tk(`settings.form.clusters.family.${family}`, {}, family)}</b>
            <span class="muted does">{tk(`settings.weaker.guard.does.${family}`, {}, '')}</span>
          </span>
          {@render way(true)}
          {@render way(false)}
        </div>
      {/each}
    {/each}
    <span class="muted">{t('settings.weaker.guard.still')}</span>
    <ul class="still">
      {#each STILL as k (k)}
        <li><span class="tick" aria-hidden="true">✓</span><span><b>{t(`settings.weaker.guard.${k}`)}</b><br /><span class="muted">{t(`settings.weaker.guard.${k}.note`)}</span></span></li>
      {/each}
    </ul>
  </div>
{/if}

<style>
  .guard {
    display: grid;
    gap: var(--s2);
    min-width: 0;
    margin: var(--s2) 0;
    container-type: inline-size;
  }
  .row {
    display: grid;
    grid-template-columns: minmax(10rem, 1fr) repeat(2, minmax(0, 1.6fr));
    gap: var(--s3);
    align-items: center;
  }
  .family {
    padding: var(--s3) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: linear-gradient(var(--layer), var(--surface) 35%, var(--surface) 65%, var(--layer));
  }
  .name {
    display: grid;
    gap: var(--s1);
  }
  .does {
    white-space: pre-line;
  }
  .name b {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .which {
    display: none;
  }
  .way {
    display: grid;
    gap: var(--s1);
    justify-items: center;
    min-width: 0;
  }
  .line {
    display: flex;
    align-items: center;
    width: 100%;
  }
  .box {
    display: flex;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    font-weight: 600;
    white-space: nowrap;
  }
  .pipe {
    flex: 1;
    min-width: 0.5rem;
    height: 0.8rem;
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 30%, transparent), color-mix(in srgb, var(--bad) 80%, transparent));
  }
  .guarded .pipe {
    background: linear-gradient(90deg, color-mix(in srgb, var(--mute) 30%, transparent), color-mix(in srgb, var(--mute) 80%, transparent));
  }
  .gate {
    flex: none;
    display: grid;
    place-items: center;
    width: 2.8rem;
    height: 2.8rem;
    border: 1.5px dashed var(--bad);
    border-radius: var(--r1);
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 40%, transparent), color-mix(in srgb, var(--bad) 55%, transparent)) center / 100% 0.8rem no-repeat;
  }
  .guarded .gate {
    border: 1.5px solid var(--mute);
    background: var(--layer);
  }
  .under {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .guarded .under {
    color: var(--muted);
    font-weight: 400;
  }
  .bad {
    color: var(--bad-ink);
  }
  .muted {
    color: var(--muted);
  }
  .still {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s3) var(--s4);
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .still li {
    display: flex;
    gap: var(--s2);
  }
  .tick {
    color: var(--ok-ink);
    font-weight: 700;
  }
  @container (max-width: 44rem) {
    .row {
      grid-template-columns: minmax(0, 1fr);
    }
    .heads {
      display: none;
    }
    .which {
      display: block;
    }
  }
</style>
