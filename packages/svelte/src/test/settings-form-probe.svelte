<!-- One card's settings form under a dashboard context, for its tests. -->
<script lang="ts">
  import type { CardSetting, CardSettings } from '../slots';
  import {
    type DashboardContext,
    setDashboardContext,
  } from '../shell/dashboard/context';
  import SettingsForm from '../shell/dashboard/settings/settings-form.svelte';

  let {
    dashboard,
    schema,
    config,
    onchange,
  }: {
    dashboard: DashboardContext;
    schema: readonly CardSetting[];
    config: CardSettings;
    onchange: (next: CardSettings) => void;
  } = $props();

  // svelte-ignore state_referenced_locally
  setDashboardContext(dashboard);

  const label = (text: string): string => text;
</script>

<SettingsForm {schema} {config} {label} {onchange} />
