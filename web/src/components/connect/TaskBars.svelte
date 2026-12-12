<script lang="ts">
  // The tasks of a connector: a bar each (number, worker, state in a shape and in a word, never the colour alone), or the table of the
  // sheet of v33. The restart of a task (`task-restart`) is offered when the page can act; the click only opens its form.
  import ViewSwitch from '../frame/ViewSwitch.svelte';
  import type { Connector } from '../../lib/api';
  import { tone } from '../../lib/connect';
  import { t, tk } from '../../lib/i18n';

  let { tasks, table, onview, canAct = false, acting = 0, onrestart }: { tasks: Connector['tasks']; table: boolean; onview: (v: 'bars' | 'table') => void; canAct?: boolean; acting?: number; onrestart?: (id: number) => void } = $props();

  const stateWord = (s: string) => tk(`connect.state.${s}`, {}, s);
  /** The shape of a state: a dot running, a cross failed, two bars paused, a triangle anything else. */
  const shape = (s: string) => (s === 'RUNNING' ? '●' : s === 'FAILED' ? '✕' : s === 'PAUSED' ? '❚❚' : '▲');
  const views = [
    { id: 'bars', titre: t('connector.tasks.bars'), picto: 'overview' as const, testid: 'connector-sheet-tasks-bars' },
    { id: 'table', titre: t('connect.as.table'), picto: 'configuration' as const, testid: 'connector-sheet-tasks-table' },
  ];
</script>

<section class="tasks" aria-label={t('connect.tasks')} data-testid="connector-sheet-tasks">
  <header>
    <h3>{t('connect.tasks')}</h3>
    {#if tasks.length}<ViewSwitch items={views} valeur={table ? 'table' : 'bars'} onchange={(v) => onview(v === 'table' ? 'table' : 'bars')} />{/if}
  </header>
  {#if !tasks.length}
    <p class="muted small">{t('connect.noTasks')}</p>
  {:else if table}
    <table class="data dense" data-testid="connector-task-table">
      <thead><tr><th class="num">{t('connect.task')}</th><th>{t('connect.col.state')}</th><th>{t('connect.worker')}</th>{#if canAct}<th></th>{/if}</tr></thead>
      <tbody>
        {#each tasks as task (task.id)}
          <tr data-testid="connector-task" data-task={task.id} data-state={task.state}>
            <td class="num mono">{task.id}</td>
            <td><span class="pill {tone(task.state)}" data-testid="task-state"><i></i>{stateWord(task.state)}</span></td>
            <td class="mono">{task.worker ?? ''}</td>
            {#if canAct}<td class="row-act"><button type="button" class="act" aria-pressed={acting === task.id} onclick={() => onrestart?.(task.id)} data-testid="task-restart">{t('connect.act.restart')}</button></td>{/if}
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <ul data-testid="connector-sheet-task-bars">
      {#each tasks as task (task.id)}
        <li class:has-act={canAct} data-testid="connector-sheet-task-bar" data-task={task.id} data-state={task.state}>
          <span class="id mono">{t('connect.causes.task', { id: task.id })}</span>
          <span class="bar {tone(task.state)}" aria-hidden="true"></span>
          <span class="state {tone(task.state)}" data-testid="connector-sheet-task-state"><b aria-hidden="true">{shape(task.state)}</b> {stateWord(task.state)}</span>
          <span class="worker mono muted">{task.worker ?? t('connector.sum.noWorker')}</span>
          {#if canAct}<button type="button" class="act" aria-pressed={acting === task.id} onclick={() => onrestart?.(task.id)} data-testid="task-restart">{t('connect.act.restart')}</button>{/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s3);
  }
  h3 {
    margin: 0;
  }
  ul {
    list-style: none;
    margin: var(--s2) 0 0;
    padding: 0;
    display: grid;
    gap: var(--s2);
  }
  li {
    display: grid;
    grid-template-columns: 6rem minmax(3rem, 1fr) 9rem minmax(0, 12rem);
    align-items: center;
    gap: var(--s3);
  }
  li.has-act {
    grid-template-columns: 6rem minmax(3rem, 1fr) 9rem minmax(0, 12rem) auto;
  }
  .bar {
    height: 10px;
    border-radius: var(--r1);
    background: var(--warn);
  }
  .bar.ok {
    background: var(--ok);
  }
  .bar.bad {
    background: var(--bad);
  }
  .bar.idle {
    background: var(--border-strong);
  }
  .state {
    font-size: var(--t2);
    white-space: nowrap;
  }
  .state.ok {
    color: var(--ok-ink);
  }
  .state.bad {
    color: var(--bad-ink);
  }
  .state.warn {
    color: var(--warn-ink);
  }
  .worker {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
