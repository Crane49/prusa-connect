<!--
  The frame of a guide that has a page of its own. A wide region shows the
  steps down the side and the open step in one card beside them. A narrow one
  shows which step of how many is open, with a thin bar.

  Which step is open belongs to the caller, because the answers decide it. The
  list of steps has to stay the same from the first step to the last one, so a
  person can count on it.

  A step may open by itself. The control with the focus leaves the page then,
  so the heading takes the focus, and a screen reader is told which step it is.
-->
<script lang="ts">
  import ArrowLeftIcon from '@lucide/svelte/icons/arrow-left';
  import { tick, untrack } from 'svelte';

  import { t } from '../../i18n';
  import Button from '../button/button.svelte';
  import Card from '../card/card.svelte';
  import CardContent from '../card/card-content.svelte';
  import Progress from '../progress/progress.svelte';
  import StepList from '../step-list/step-list.svelte';
  import type { StepWizardProps } from './types';

  let {
    label,
    steps,
    current,
    finished = false,
    title,
    lead,
    heading = $bindable(),
    onback,
    backDisabled = false,
    leading,
    actions,
    before,
    children,
  }: StepWizardProps = $props();

  const position = $derived(steps.findIndex((step) => step.id === current));

  let region = $state<HTMLElement>();
  let announced = $state('');
  let opened = untrack(() => current);
  // Before the change, while the control with the focus is still on the page.
  $effect.pre(() => {
    if (current === opened) return;
    opened = current;
    const inside =
      region?.contains(document.activeElement) === true ? region : undefined;
    void tick().then(() => {
      announced = t('primitives.stepWizard.opened', {
        current: position + 1,
        total: steps.length,
        step: steps[position]?.label ?? '',
      });
      // A heading of `before` comes first in the region, so the tag alone
      // would find the wrong one.
      inside?.querySelector<HTMLElement>('[data-part="step-heading"]')?.focus();
    });
  });
</script>

<!-- The width read is the region's, never the window's. -->
<div
  bind:this={region}
  class="@container/wizard"
  data-part="wizard"
  data-step={current}
>
  <p class="sr-only" role="status">{announced}</p>
  <div class="flex flex-col gap-4 @3xl/wizard:flex-row @3xl/wizard:gap-8">
    <aside class="hidden w-56 shrink-0 pbs-6 @3xl/wizard:block">
      <StepList
        {label}
        {steps}
        current={finished ? steps.length : position}
        connected
      />
    </aside>

    <div class="flex flex-col gap-2 @3xl/wizard:hidden" data-part="progress">
      <p class="text-sm text-muted-foreground">
        {t('primitives.stepWizard.position', {
          current: position + 1,
          total: steps.length,
          step: steps[position]?.label ?? '',
        })}
      </p>
      <!-- The bar draws at its own height, and a class handed in cannot take
           it lower, so this box clips it to a thin line. -->
      <div class="h-1 overflow-hidden rounded-sm">
        <Progress
          value={Math.round(((position + 1) / steps.length) * 100)}
          aria-label={label}
        />
      </div>
    </div>

    <div class="flex min-w-0 flex-1 flex-col gap-4 @3xl/wizard:max-w-2xl">
      {@render before?.()}

      <Card data-part="step-card">
        <CardContent class="flex flex-col gap-6">
          <header class="flex flex-col gap-1">
            <h2
              bind:this={heading}
              data-part="step-heading"
              tabindex="-1"
              class="text-xl font-semibold outline-none"
            >
              {title}
            </h2>
            {#if lead !== undefined}
              <p class="text-sm text-muted-foreground">{lead}</p>
            {/if}
          </header>

          {@render children()}

          {#if onback !== undefined || leading !== undefined || actions !== undefined}
            <nav
              aria-label={t('primitives.stepWizard.nav')}
              class="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4"
            >
              {#if onback !== undefined}
                <Button
                  variant="ghost"
                  disabled={backDisabled}
                  onclick={onback}
                >
                  <ArrowLeftIcon aria-hidden="true" />
                  {t('primitives.back')}
                </Button>
              {:else if leading !== undefined}
                {@render leading()}
              {:else}
                <span></span>
              {/if}
              {@render actions?.()}
            </nav>
          {/if}
        </CardContent>
      </Card>
    </div>
  </div>
</div>
