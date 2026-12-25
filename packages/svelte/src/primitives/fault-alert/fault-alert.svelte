<!--
  A refusal: what failed, what to do about it, and the code for whoever is
  asked for help.

  `folded` is for a page that explains the refusal in its own words. The line
  of the server, the code and the trace then wait under a closed section, and
  the alert reads as one sentence and one piece of advice.
-->
<script lang="ts">
  import TriangleAlertIcon from '@lucide/svelte/icons/triangle-alert';

  import { t } from '../../i18n';
  import { Alert, AlertDescription, AlertTitle } from '../alert';
  import {
    Collapsible,
    CollapsibleContent,
    CollapsibleTrigger,
  } from '../collapsible';
  import CopyButton from '../copy-button/copy-button.svelte';
  import { reportHref } from './report';
  import type { FaultAlertProps } from './types';

  let {
    fault,
    children,
    folded = false,
    actions,
    class: className,
  }: FaultAlertProps = $props();

  const report = reportHref();
</script>

{#snippet technical(fault: NonNullable<FaultAlertProps['fault']>)}
  {#if fault.code}<code class="block text-xs">{fault.code}</code>{/if}
  {#if fault.traceId}
    <span class="mt-1 flex items-center gap-1 text-xs text-muted-foreground">
      {t('primitives.faultAlert.traceId')}
      <code>{fault.traceId}</code>
      <CopyButton
        value={fault.traceId}
        label={t('primitives.copyNamed', {
          name: t('primitives.faultAlert.traceId'),
        })}
        size="icon-sm"
      />
    </span>
  {/if}
{/snippet}

{#if fault}
  <Alert variant="destructive" class={className}>
    <TriangleAlertIcon aria-hidden="true" />
    <!-- The sentence that says what failed is read whole. -->
    <AlertTitle class="line-clamp-none">{fault.title}</AlertTitle>
    {#if fault.detail !== undefined || fault.action !== undefined || fault.code !== undefined || fault.traceId !== undefined || report !== undefined || children !== undefined || actions !== undefined}
      <AlertDescription class="wrap-anywhere">
        {#if fault.detail && !folded}<span class="block">{fault.detail}</span
          >{/if}
        {#if fault.action}<span class="block">{fault.action}</span>{/if}
        {@render children?.()}
        {#if !folded}{@render technical(fault)}{/if}
        {#if report}
          <a
            href={report}
            class="block rounded-sm text-xs underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background focus-visible:outline-none"
          >
            {t('primitives.faultAlert.report')}
          </a>
        {/if}
        {#if actions}
          <span class="mt-1 flex flex-wrap gap-2">{@render actions()}</span>
        {/if}
        {#if folded && (fault.detail ?? fault.code ?? fault.traceId) !== undefined}
          <Collapsible class="w-full">
            <CollapsibleTrigger variant="inline">
              {t('primitives.faultAlert.details')}
            </CollapsibleTrigger>
            <CollapsibleContent>
              {#if fault.detail}<span class="block">{fault.detail}</span>{/if}
              {@render technical(fault)}
            </CollapsibleContent>
          </Collapsible>
        {/if}
      </AlertDescription>
    {/if}
  </Alert>
{/if}
