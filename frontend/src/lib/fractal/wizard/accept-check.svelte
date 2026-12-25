<!-- What the server is about to do, before it does it. -->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { KeyValueList } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import type { AcceptFlow } from './accept-flow.svelte';
  import EncryptionChange from './encryption-change.svelte';
  import InstallRequests from './install-requests.svelte';

  const { flow }: { flow: AcceptFlow } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard';

  const encryption = $derived(
    flow.request?.tls ?? flow.setup.link?.procedure?.tls ?? 'auto',
  );
</script>

<KeyValueList
  rows={[
    {
      id: 'address',
      label: t(`${KEY}.accept.address`),
      value: flow.request?.address,
    },
    {
      id: 'encryption',
      label: t(`${KEY}.encryption.title`),
      value: t(`${KEY}.encryption.${encryption}`),
    },
    // A link that does not run does not say how new servers connect.
    ...(flow.asksFirst === undefined
      ? []
      : [
          {
            id: 'approval',
            label: t(`${KEY}.accept.approval`),
            value: t(
              `${KEY}.accept.approval.${flow.asksFirst ? 'ask' : 'open'}`,
            ),
          },
        ]),
  ]}
/>
{#if flow.install !== undefined}
  <InstallRequests install={flow.install} />
{/if}
{#if flow.replacesEncryption}
  <EncryptionChange />
{/if}
