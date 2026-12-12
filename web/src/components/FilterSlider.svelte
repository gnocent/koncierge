<script lang="ts">
  // A threshold of a list ("at least") on a scale of notches, kept in the address as
  // the parameter of the API. The first notch is "no threshold" and removes the
  // parameter. The scale may be in another unit than the parameter (MiB for bytes).
  import { router } from '../lib/router.svelte';
  import { t } from '../lib/i18n';
  import StepSlider from './StepSlider.svelte';

  let {
    label,
    param,
    marks,
    scale = 1,
    short,
    words,
    unit,
    decimals = false,
    off,
    name,
  }: {
    label: string;
    /** The parameter of the address and of the API. */
    param: string;
    /** The notches, in the unit of the scale, the first one being 0 (no threshold). */
    marks: number[];
    /** How many units of the parameter make one of the scale. */
    scale?: number;
    short: (v: number) => string;
    words: (v: number) => string;
    unit?: string;
    decimals?: boolean;
    /** Why the threshold cannot be set now: the slider is greyed and says so. */
    off?: string;
    name: string;
  } = $props();

  const value = $derived((router.num(param) ?? 0) / scale);

  // A value typed is kept after a pause, not at every key; a notch at once.
  let timer: ReturnType<typeof setTimeout> | undefined;
  function change(v: number | null) {
    if (v === null) return;
    clearTimeout(timer);
    const apply = () => router.set({ [param]: v > 0 ? Math.round(v * scale) : null, offset: null });
    if (marks.includes(v)) apply();
    else timer = setTimeout(apply, 350);
  }
  // Left before the moment: the value must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));
</script>

<div class="slider" class:off inert={!!off} data-testid={`${name}-box`}>
  <StepSlider
    {label}
    {marks}
    {value}
    onchange={change}
    short={(v) => (v === 0 ? t('filter.noMinShort') : short(v))}
    words={(v) => (v === 0 ? t('filter.noMin') : words(v))}
    impossible={(v) => !!off && v > 0}
    exact={off ? undefined : { unit, decimals }}
    {name}
  />
  {#if off}<p class="why muted" data-testid={`${name}-off`}>{off}</p>{/if}
</div>

<style>
  .slider {
    /* Wide enough for the labels of the notches not to touch. */
    flex: 1 1 24rem;
    min-width: 20rem;
  }
  .why {
    margin: 0;
    font-size: 0.76rem;
  }
</style>
