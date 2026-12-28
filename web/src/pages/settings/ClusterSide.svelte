<script lang="ts">
  import Ways from '../../components/frame/Ways.svelte';
  import { newTab } from './newTab';
  // A cluster in the right column. Chosen among the boxes: what waits, else what it is, and the way to its form. In its form: what the
  // draft changes, else what it is, and the way back.
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { num } from '../../lib/format';
  import { t, tk } from '../../lib/i18n';
  import { settingsState } from '../../lib/settingsState.svelte';
  import { tlsWord, type ClusterFacts, type Move } from './facts';

  let {
    cluster: c,
    moves,
    at,
    readOnly,
    reason,
    onedit,
    editing,
    gone = false,
  }: {
    cluster: ClusterFacts;
    moves: Move[];
    at: string;
    readOnly: boolean;
    reason?: string;
    onedit?: () => void;
    /** The saved text has it no more and it is still followed. */
    gone?: boolean;
    /** Its form is open: when the draft takes effect, the version it becomes, and the way back (none past the form). */
    editing?: { how: 'hot' | 'partial' | 'restart'; next: number; back?: () => void };
  } = $props();

  const family = (f: string) => tk(`settings.form.clusters.family.${f}`, {}, f).toLowerCase();
  const gate = (k: string, v: unknown) => (typeof v === 'boolean' ? t(`settingsFrame.side.${k as 'write'}.${v ? 'open' : 'shut'}`) : '');
  const NAMES = { link: 'settingsFrame.side.linkName',
    write: 'settingsFrame.side.write', security: 'settingsFrame.side.security', produce: 'settingsFrame.side.produce', approval: 'settingsFrame.side.approval', max: 'settingsFrame.side.partitions',
    name: 'settingsFrame.side.name', env: 'settingsFrame.side.env', principal: 'settingsFrame.side.principal', maxReplication: 'settingsFrame.side.replicas', move: 'settingsFrame.side.move',
    maxReplay: 'settingsFrame.side.replay', strict: 'settingsFrame.side.beyond', also: 'settingsFrame.side.collected', keep: 'settingsFrame.side.history',
  } as const;
  const label = (k: Move['k']) => (k === 'tls' ? 'TLS' : k === 'brokers' ? 'Brokers' : t(NAMES[k]));

  // The words of a value, the same whether it is what the cluster has or one side of what waits.
  const tlsSaid = (w: string) => t(`settingsFrame.side.${w as 'yes'}`);
  const principalSaid = (p: string) => p.replace(/^User:/, '') || t('settingsFrame.values.unset');
  const atMost = (n: number) => t('settingsFrame.side.atMost', { n: num(n) });
  const between = (min: number, max: number) => t('settingsFrame.side.throttle', { min: num(min), max: num(max) });
  const beyond = (strict: boolean) => t(strict ? 'settingsFrame.side.blocks' : 'settingsFrame.side.warns');
  const collected = (also: string[]) => (also.length ? also.map((k) => t(`settingsFrame.box.${k as 'agents'}`)).join(', ') : 'brokers');
  const kept = (v: string) => (/^\d+h$/.test(v) ? t('settingsFrame.side.days', { n: num(parseInt(v, 10) / 24) }) : v || t('settingsFrame.values.unset'));

  function said(k: Move['k'], v: string | number | boolean): string {
    if (k === 'write' || k === 'security' || k === 'produce') return gate(k, v);
    if (k === 'max') return num(v as number);
    if (k === 'env') return t(`home.environment.${(v as 'production') || 'none'}`);
    if (k === 'tls') return tlsSaid(String(v));
    if (k === 'principal') return principalSaid(String(v));
    if (k === 'brokers') return String(v) || t('settingsFrame.side.simulated');
    if (k === 'maxReplication') return atMost(v as number);
    if (k === 'move') return between(...(String(v).split('-').map(Number) as [number, number]));
    if (k === 'maxReplay') return `${num(v as number)} msg`;
    if (k === 'strict') return beyond(v as boolean);
    if (k === 'also') return collected(String(v).split(',').filter(Boolean));
    if (k === 'keep') return kept(String(v));
    return String(v) || t('settingsFrame.values.unset');
  }

  const rows = $derived(
    moves.length
      ? [...moves.map((m) => {
          if (m.k === 'approval') return { label: label(m.k), before: m.was === undefined ? undefined : family(String(m.was)), value: m.now === undefined ? t('settingsFrame.side.noAgreement') : `+ ${family(String(m.now))}`, tone: 'warn' as const };
          if (m.k === 'link') return { label: label(m.k), value: t('settingsFrame.side.link'), tone: 'warn' as const };
          return { label: label(m.k), before: said(m.k, m.was!), value: said(m.k, m.now!), tone: 'warn' as const };
        }), ...(editing ? [{ label: t('settingsForms.side.applies'), value: t(`settingsForms.side.applies.${editing.how}`) }, { label: t('settingsForms.side.becomes'), value: t('settingsForms.side.version', { n: editing.next }) }] : [])]
      : [
          ...(c.id !== c.name ? [{ label: t('settingsFrame.side.id'), value: c.id }] : []),
          ...(c.sim ? [{ label: 'Brokers', value: t('settingsFrame.side.simulated') }] : c.brokers.map((b) => ({ label: 'Broker', value: b }))),
          { label: 'TLS', value: tlsSaid(tlsWord(c)) },
          ...(c.principal ? [{ label: label('principal'), value: principalSaid(c.principal) }] : []),
          { label: label('approval'), value: c.families.length ? c.families.map(family).join(', ') : t('settingsFrame.side.none') },
          { label: label('max'), value: atMost(c.max) },
          { label: label('maxReplication'), value: atMost(c.maxReplication) },
          { label: label('move'), value: between(c.minThrottle, c.maxThrottle) },
          { label: label('maxReplay'), value: said('maxReplay', c.maxReplay) },
          { label: label('strict'), value: beyond(c.strict) },
          { label: label('also'), value: collected(c.also) },
          ...(c.keep ? [{ label: label('keep'), value: kept(c.keep) }] : []),
        ],
  );
  const compare = $derived.by(() => {
    const o = settingsState.overview;
    return !editing && o && moves.length && o.saved !== o.applied ? `/settings?view=versions&version=${o.saved}${o.applied ? `&against=${o.applied}` : ''}` : undefined;
  });
</script>

<ObjectDetail
  icon="cluster"
  title={c.name || t('settings.form.clusters.newOne')}
  {rows}
  links={[]}
  actions={readOnly || !onedit ? [] : [{ text: t(moves.length ? 'settingsFrame.side.again' : 'settings.form.clusters.editThis'), onclick: onedit, testid: `settings-cluster-open:${at}` }]}
>
  {#snippet after()}
    <div class="ways">
      {#if gone}<span class="warn" data-testid="settings-cluster-gone">{t('settingsFrame.side.gone')}</span>{/if}
      {#if editing?.back}<button type="button" class="act" onclick={editing.back} data-testid="settings-cluster-back">‹ {t('settingsForms.back')}</button>{/if}
      {#if readOnly}<span class="muted">{reason ? tk(`settings.reason.${reason}`) : t('settings.tag.readOnly')}</span>{/if}
      {#if compare}<a class="act" data-go href={compare}>{t('settingsFrame.side.compare')}</a>{/if}
      <Ways
        ways={[
          // A new tab: leaving the page would drop the drafts.
          ...(c.id ? [newTab(`/c/${encodeURIComponent(c.id)}`)] : []),
          newTab('/koncierge/rights'),
        ]}
      />
    </div>
  {/snippet}
</ObjectDetail>

<style>
  .ways {
    display: grid;
    gap: var(--s2);
  }
  .muted {
    color: var(--muted);
  }
  .warn {
    color: var(--warn-ink);
  }
</style>
