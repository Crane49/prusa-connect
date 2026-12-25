<!--
  What the administrator of the other server needs: what to do there, the
  address, the fingerprint and the ports. A server that is set up opens on it.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { CopyField, NumberedStep } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import { handedOutOf } from '../fingerprint';
  import Fingerprint from '../fingerprint.svelte';
  import type { AcceptFlow } from './accept-flow.svelte';
  import PortsToPublish from './ports-to-publish.svelte';

  const { flow }: { flow: AcceptFlow } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard';

  const procedure = $derived(flow.setup.link?.procedure);
  const fingerprint = $derived(handedOutOf(procedure));
</script>

<ol class="flex flex-col gap-5">
  <NumberedStep number={1}>
    {t(`${KEY}.accept.connect.open`, { page: t('app.nav.fractal') })}
  </NumberedStep>
  <NumberedStep number={2}>
    {t(`${KEY}.accept.connect.choose`, { action: t(`${KEY}.join.title`) })}
  </NumberedStep>
  <NumberedStep number={3}>
    <span>{t(`${KEY}.accept.connect.address`)}</span>
    <CopyField label={t(`${KEY}.accept.address`)} value={flow.address} />
  </NumberedStep>
  {#if fingerprint !== undefined}
    <NumberedStep number={4}>
      <span>{t(`${KEY}.accept.connect.fingerprint`)}</span>
      <Fingerprint server={flow.address} value={fingerprint} />
    </NumberedStep>
  {/if}
</ol>
{#if procedure !== undefined}
  <PortsToPublish {procedure} />
{/if}
