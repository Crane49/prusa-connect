<!-- The end of the wizard: what the server above sees from now on. -->
<script lang="ts">
  import CircleCheckIcon from '@lucide/svelte/icons/circle-check';
  import { translateFor } from '@prusa/connect-ui/i18n';

  import { APP_NAMESPACE } from '../../i18n';
  import type { JoinFlow } from './join-flow.svelte';
  import { aboveNameOf, ownNameOf } from './names';

  const { flow }: { flow: JoinFlow } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.join.connected';

  const above = $derived(aboveNameOf(flow.link));
</script>

<div
  class="flex items-start gap-3 rounded-md border border-border bg-success-surface p-4"
  aria-live="polite"
  data-part="connected"
>
  <CircleCheckIcon
    aria-hidden="true"
    class="size-6 shrink-0 text-success-text"
  />
  <div class="flex min-w-0 flex-col gap-1">
    <p class="font-medium wrap-anywhere">
      {t(`${KEY}.pair`, { server: ownNameOf(flow.link), above })}
    </p>
    <p class="text-sm text-muted-foreground">
      {t(`${KEY}.${flow.access}`, { above })}
    </p>
  </div>
</div>
