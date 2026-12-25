<!-- Where the other servers reach this one (ADR-20261222-ayn rule 25). -->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Field, Input } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import type { AcceptFlow } from './accept-flow.svelte';
  import EncryptionFields from './encryption-fields.svelte';
  import { refusedFieldOf } from './setup-fault';

  const { flow }: { flow: AcceptFlow } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard';
</script>

<Field
  label={t(`${KEY}.accept.address`)}
  description={t(`${KEY}.accept.address.note`)}
  error={refusedFieldOf(flow.setup.fault) === 'address'
    ? t(`${KEY}.accept.address.fault`)
    : ''}
  control={Input}
  controlProps={{
    value: flow.draft.address,
    autocomplete: 'off',
    spellcheck: false,
    placeholder: 'hq.example.com',
    oninput: (event: Event & { currentTarget: HTMLInputElement }) => {
      flow.draft.address = event.currentTarget.value;
      flow.setup.dismiss();
    },
  }}
/>
<EncryptionFields {flow} />
{#if flow.installs}
  <p class="text-sm text-muted-foreground">{t(`${KEY}.installs`)}</p>
{/if}
