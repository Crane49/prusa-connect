<!--
  One fingerprint, in the same groups and with the same name wherever a person
  meets it. Two people compare it on two servers, so a row ends at the same
  group on both.
-->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { CopyButton } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../i18n';
  import { fingerprintGroupsOf } from './fingerprint';

  const {
    server,
    value,
    use,
  }: {
    server: string;
    value: string;
    /** What it is for, where a page shows more fingerprints of one server. */
    use?: string | undefined;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const id = $props.id();

  const label = $derived(
    t('app.fractal.network.wizard.fingerprint', { server }),
  );
  const groups = $derived(fingerprintGroupsOf(value));
</script>

<div
  role="group"
  aria-labelledby={id}
  data-part="fingerprint"
  class="flex flex-col gap-2 rounded-md border border-border p-4"
>
  <div class="flex items-center justify-between gap-2">
    <div {id} class="flex min-w-0 flex-col">
      <p class="text-sm font-medium wrap-anywhere">{use ?? label}</p>
      {#if use !== undefined}
        <p class="text-xs wrap-anywhere text-muted-foreground">{label}</p>
      {/if}
    </div>
    <CopyButton {value} />
  </div>
  <code class="grid w-fit grid-cols-4 gap-x-4 gap-y-1 text-sm font-semibold">
    {#each groups as group, at (at)}<span>{`${group} `}</span>{/each}
  </code>
</div>
