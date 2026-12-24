<!--
  What the server above may do, and the last thing a person agrees to before
  the request goes out: what the extension asks for when it is missing, which
  setting the join removes (ADR-20261222-34r rule 35), and that a server gives
  up the place it has (ADR-20261222-ayn rules 24 and 27).
-->
<script lang="ts">
  import type { Fleet } from '@prusa/connect-ui/data';
  import { formatList, translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Checkbox,
    Label,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import AccessChoice from './access-choice.svelte';
  import InstallRequests from './install-requests.svelte';
  import type { JoinFlow } from './join-flow.svelte';

  const {
    flow,
    fleet,
  }: {
    flow: JoinFlow;
    fleet: Pick<Fleet, 'devices' | 'loaded' | 'error' | 'load'>;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard';
</script>

<AccessChoice
  {flow}
  {fleet}
  question={t(`${KEY}.access.question`, { above: flow.address })}
/>
{#if flow.install !== undefined}
  <InstallRequests install={flow.install} />
{/if}
{#if flow.resets.length > 0}
  <Alert variant="warning">
    <AlertTitle>{t(`${KEY}.resets.title`)}</AlertTitle>
    <AlertDescription>
      {t(`${KEY}.join.resets.note`, {
        settings: formatList(flow.resets, 'conjunction'),
      })}
    </AlertDescription>
  </Alert>
{/if}
{#if flow.place !== undefined}
  <Alert variant="warning">
    <AlertTitle>{t(`${KEY}.join.place.title`)}</AlertTitle>
    <AlertDescription>
      {t(`${KEY}.join.place.note`, { place: flow.place })}
    </AlertDescription>
  </Alert>
  <Label variant="option">
    <Checkbox bind:checked={flow.draft.placeGivenUp} />
    {t(`${KEY}.join.place.confirm.label`)}
  </Label>
{/if}
