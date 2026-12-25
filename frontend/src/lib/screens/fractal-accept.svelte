<!--
  The wizard that lets other servers connect to this one (ADR-20261222-ayn
  rule 24).
-->
<script lang="ts">
  import { browserTabStorage } from '@prusa/connect-ui';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { onMount, untrack } from 'svelte';

  import { AcceptFlow, AcceptWizard, SetupPage } from '../fractal/wizard';
  import { APP_NAMESPACE } from '../i18n';
  import { isFractalChange, PATHS } from '../routes';
  import type { AppContext } from '../screens';

  const { ctx }: { ctx: AppContext } = $props();

  const t = translateFor(APP_NAMESPACE);

  // The change begins once. After that the draft of the wizard keeps it.
  const change = untrack(() => isFractalChange(ctx.search));
  onMount(() => {
    if (change) ctx.go(PATHS.fractalAccept, { replace: true });
  });
</script>

<SetupPage link={ctx.link} title={t('app.fractal.network.wizard.accept.title')}>
  <AcceptWizard
    begin={() =>
      new AcceptFlow(ctx.linkSetup(), location.hostname, {
        change,
        storage: browserTabStorage(),
      })}
    link={ctx.link}
  />
</SetupPage>
