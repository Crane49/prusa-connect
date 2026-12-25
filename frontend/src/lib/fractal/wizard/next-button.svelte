<!--
  The primary button of a step. A press while a request is on its way does
  nothing, and after a refusal the button says that it asks again. After an
  answer that never came it looks how it went, because the server may still be
  at it and a second request would start it again.
-->
<script lang="ts">
  import ArrowRightIcon from '@lucide/svelte/icons/arrow-right';
  import type { LinkSetup } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Button } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';

  const {
    setup,
    label,
    againLabel = label,
    disabled = false,
    form,
    onnext,
  }: {
    setup: LinkSetup;
    label: string;
    /** What the button says once the server refused the last request. */
    againLabel?: string;
    disabled?: boolean;
    /** The id of a form the button sends, so Enter in a field does too. */
    form?: string;
    onnext?: () => void;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
</script>

{#if setup.unanswered}
  <Button pending={setup.busy} onclick={() => void setup.look()}>
    {t('app.fractal.network.wizard.look')}
  </Button>
{:else}
  <Button
    type={form === undefined ? 'button' : 'submit'}
    {form}
    {disabled}
    pending={setup.busy}
    onclick={onnext}
  >
    {setup.fault === undefined ? label : againLabel}
    <ArrowRightIcon aria-hidden="true" />
  </Button>
{/if}
