// The platform accesses, read once for the block of the settings (its count) and for the section, which reads them again after a change.
import { platformApi, type PlatformAccess } from './api';
import { session } from './session.svelte';

class PlatformState {
  list = $state.raw<PlatformAccess[] | null>(null);
  /** Why they could not be read. */
  failure = $state('');

  async refresh() {
    try {
      this.list = await platformApi.list();
      this.failure = '';
    } catch (e) {
      this.failure = (e as Error).message;
    }
  }
}

export const platformState = new PlatformState();

// What a session read is not kept for the next one: the list goes when the person is signed out.
$effect.root(() => {
  $effect(() => {
    if (session.needsLogin) {
      platformState.list = null;
      platformState.failure = '';
    }
  });
});
