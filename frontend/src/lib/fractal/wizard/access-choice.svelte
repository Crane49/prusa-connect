<!--
  What the server above may do here (ADR-20261222-34r rules 24 to 27), for the
  join and for a change after it.
-->
<script lang="ts">
  import EyeIcon from '@lucide/svelte/icons/eye';
  import ListChecksIcon from '@lucide/svelte/icons/list-checks';
  import SlidersHorizontalIcon from '@lucide/svelte/icons/sliders-horizontal';
  import type { Fleet } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { ChoiceCards } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import type { AccessDraft } from './access';
  import PrinterPicker from './printer-picker.svelte';

  const {
    flow,
    fleet,
    question,
  }: {
    flow: { readonly draft: AccessDraft };
    fleet: Pick<Fleet, 'devices' | 'loaded' | 'error' | 'load'>;
    /** The question the choice answers, which the heading above it asks. */
    question: string;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.access';

  const CHOICES = [
    { value: 'view', icon: EyeIcon },
    { value: 'all', icon: SlidersHorizontalIcon },
    { value: 'selected', icon: ListChecksIcon },
  ] as const;
</script>

<ChoiceCards
  label={question}
  value={flow.draft.access}
  options={CHOICES.map(({ value, icon }) => ({
    value,
    icon,
    title: t(`${KEY}.${value}`),
    note: t(`${KEY}.${value}.note`),
  }))}
  onchange={(access: AccessDraft['access']) => {
    flow.draft.access = access;
  }}
/>
{#if flow.draft.access === 'selected'}
  <PrinterPicker
    {fleet}
    chosen={flow.draft.devices}
    onChoose={(ids: string[]) => {
      flow.draft.devices = ids;
    }}
  />
{/if}
