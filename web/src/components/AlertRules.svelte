<script lang="ts">
  // The editor of a rule (`?edit=<name>` for one that exists, `?new=1` and what it starts from for a new one), in the place of the drawing.
  import RuleEditor from './rules/RuleEditor.svelte';
  import type { ClusterRulesView } from '../lib/api';
  import { t } from '../lib/i18n';
  import { router } from '../lib/router.svelte';
  import { startFromQuery } from '../lib/ruleEdit';

  let { cluster, view, onsaved }: { cluster: string; view: ClusterRulesView; onsaved: () => void } = $props();

  const editing = $derived(router.query.get('edit') ?? '');
  const creating = $derived(router.query.get('new') === '1' && !editing);
  const start = $derived(creating ? startFromQuery(router.query) : undefined);
  const startWords = $derived(
    start?.from?.kind === 'group' ? t('rules.ed.fromGroup', { name: start.from.name }) : start?.from?.kind === 'curve' ? t('rules.ed.fromCurve', { metric: start.from.metric, object: start.from.object || '—' }) : '',
  );
  const closeEditor = () => router.set({ edit: null, new: null, group: null, lag: null, metric: null, object: null, value: null, scope: null, model: null });
</script>

{#key `${editing}|${creating}`}
  <RuleEditor {cluster} {view} edit={editing} start={start?.form} from={startWords} onclose={closeEditor} {onsaved} />
{/key}
