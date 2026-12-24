<!--
  The fingerprint the server above presents. A person compares it, because
  another server may answer at the address (ADR-20261222-34r rule 18). The
  step stays when there is nothing to compare, so the steps never change.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    ChoiceCards,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import Fingerprint from '../fingerprint.svelte';
  import type { JoinFlow } from './join-flow.svelte';

  const { flow }: { flow: JoinFlow } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.join.fingerprint';

  const ANSWERS = ['same', 'differ'] as const;
</script>

{#if flow.uncompared !== undefined}
  <p class="text-sm">
    {t(`${KEY}.${flow.uncompared}`, { address: flow.address })}
  </p>
{:else if flow.fingerprint === undefined}
  <Alert variant="warning">
    <AlertDescription>{t(`${KEY}.none`)}</AlertDescription>
  </Alert>
{:else}
  <Fingerprint server={flow.address} value={flow.fingerprint} />
  <p class="text-sm">
    {t(`${KEY}.where`, {
      address: flow.address,
      page: t('app.nav.fractal'),
      section: t('app.fractal.network.accept.heading'),
    })}
  </p>
  <div class="flex flex-col gap-3">
    <h3 class="text-sm font-medium">{t(`${KEY}.question`)}</h3>
    <ChoiceCards
      label={t(`${KEY}.question`)}
      value={flow.draft.fingerprints}
      options={ANSWERS.map((value) => ({
        value,
        title: t(`${KEY}.${value}`),
      }))}
      onchange={(answer: (typeof ANSWERS)[number]) => {
        flow.draft.fingerprints = answer;
        flow.setup.dismiss();
      }}
    />
  </div>
  {#if flow.draft.fingerprints === 'differ'}
    <Alert variant="destructive">
      <AlertTitle>{t(`${KEY}.differ.title`)}</AlertTitle>
      <AlertDescription>
        {t(`${KEY}.differ.note`, { address: flow.address })}
      </AlertDescription>
    </Alert>
  {/if}
{/if}
