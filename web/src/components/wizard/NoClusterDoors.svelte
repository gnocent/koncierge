<script lang="ts">
  // The home with no cluster, for a super administrator: the simulated cluster in one click, or the assistant.
  import { api, ApiError } from '../../lib/api';
  import { href } from '../../lib/router.svelte';
  import { t, type Key } from '../../lib/i18n';
  import Icon from '../Icon.svelte';
  import ClusterAdded from './ClusterAdded.svelte';
  import { refusal } from './refusal';

  let added = $state<{ id: string; restart: boolean } | null>(null);
  let starting = $state(false);
  let failure = $state('');

  async function demo() {
    starting = true;
    failure = '';
    try {
      // The preset "demo" of the simulator, live from the start: no replayed past.
      added = await api.addCluster({ name: t('wizard.doors.demoName' as Key), environment: 'development', sim: 'demo' });
    } catch (e) {
      failure = refusal(e as ApiError);
    } finally {
      starting = false;
    }
  }
</script>

<!-- The last box of the content takes the height left: this one does, not the card inside, which stays as tall as what it says. -->
<div>
{#if added}
  <ClusterAdded id={added.id} restart={added.restart} />
{:else}
  <div class="doors" data-testid="fleet-none">
    <h2>{t('wizard.doors.title')}</h2>
    <p class="muted">{t('wizard.doors.why')}</p>
    <div class="grid">
      <button class="door" onclick={demo} disabled={starting} data-testid="doors-demo">
        <Icon name="pic-demo" size={64} /><b>{starting ? t('wizard.doors.starting') : t('wizard.doors.demo')}</b><span>{t('wizard.doors.demoWhy')}</span>
      </button>
      <a class="door" href={href('/clusters/new')} data-testid="doors-own">
        <Icon name="pic-kafka" size={64} /><b>{t('wizard.doors.own')}</b><span>{t('wizard.doors.ownWhy')}</span>
      </a>
    </div>
    {#if failure}<p class="bad" data-testid="doors-failure">{failure}</p>{/if}
  </div>
{/if}
</div>

<style>
  .doors { max-width: 780px; margin: var(--s5) auto; text-align: center; }
  .grid { display: grid; grid-template-columns: 1fr 1fr; gap: var(--s4); margin: var(--s5) 0 var(--s3); }
  .door { display: flex; flex-direction: column; align-items: center; gap: var(--s1); background: var(--surface); border: 1.5px solid var(--border-strong); border-radius: var(--r2); padding: var(--s5) var(--s4); cursor: pointer; color: inherit; text-decoration: none; }
  .door:hover { border-color: var(--accent); }
  .door b { font-weight: 600; margin-top: var(--s2); }
  .door span { color: var(--muted); font-size: var(--t2); }
  .bad { color: var(--bad); }
</style>
