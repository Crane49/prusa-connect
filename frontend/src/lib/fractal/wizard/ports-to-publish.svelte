<!--
  The ports another server has to reach on this one. In a container they have
  to be published first, so the section is open there and has the lines for a
  compose file ready to copy.
-->
<script lang="ts">
  import type { LinkProcedure } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    CodeBlock,
    Collapsible,
    CollapsibleContent,
    CollapsibleTrigger,
    KeyValueList,
  } from '@prusa/connect-ui/primitives';
  import { untrack } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import { composeLinesOf, portRowsOf } from './ports';

  const { procedure }: { procedure: LinkProcedure } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.ports';

  const ports = $derived(procedure.ports ?? []);
  let open = $state(untrack(() => procedure.container));
</script>

{#if ports.length > 0}
  <Collapsible bind:open data-part="ports">
    <CollapsibleTrigger variant="row">
      {t(procedure.container ? `${KEY}.container.title` : `${KEY}.title`)}
    </CollapsibleTrigger>
    <CollapsibleContent>
      <div class="flex flex-col gap-3 pt-3">
        <p class="text-sm">
          {t(procedure.container ? `${KEY}.container` : `${KEY}.firewall`)}
        </p>
        <KeyValueList rows={portRowsOf(ports)} />
        {#if procedure.container}
          <CodeBlock
            label={t(`${KEY}.compose`)}
            value={composeLinesOf(ports)}
            heightClass="h-28"
          />
        {/if}
      </div>
    </CollapsibleContent>
  </Collapsible>
{/if}
