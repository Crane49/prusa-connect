<!--
  The wizard that connects this server to a server above (ADR-20261222-ayn
  rule 24).
-->
<script lang="ts">
  import { browserTabStorage } from '@prusa/connect-ui';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { onMount, untrack } from 'svelte';

  import { mainOf, restoreFocus } from '../fractal/focus';
  import { JoinFlow, JoinWizard, SetupPage } from '../fractal/wizard';
  import { APP_NAMESPACE } from '../i18n';
  import { isFractalChange, PATHS } from '../routes';
  import type { AppContext } from '../screens';

  const { ctx }: { ctx: AppContext } = $props();

  const t = translateFor(APP_NAMESPACE);

  // The change begins once. After that the draft of the wizard keeps it.
  const change = untrack(() => isFractalChange(ctx.search));
  onMount(() => {
    if (change) ctx.go(PATHS.fractalJoin, { replace: true });
  });
</script>

<SetupPage link={ctx.link} title={t('app.fractal.network.wizard.join.title')}>
  <JoinWizard
    begin={() =>
      new JoinFlow(ctx.linkSetup(), { change, storage: browserTabStorage() })}
    renames={change}
    fleet={ctx.fleet}
    oncancelled={() => {
      ctx.go(PATHS.fractal);
      void restoreFocus(mainOf);
    }}
  />
</SetupPage>
