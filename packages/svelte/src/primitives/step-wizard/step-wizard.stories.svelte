<script module lang="ts">
  import ArrowRightIcon from '@lucide/svelte/icons/arrow-right';
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import Button from '../button/button.svelte';
  import StepWizard from './step-wizard.svelte';

  const { Story } = defineMeta({
    title: 'Primitives/Step Wizard',
    component: StepWizard,
  });

  const steps = [
    { id: 'file', label: 'Prepare the file', description: 'Download it' },
    { id: 'printer', label: 'On the printer', description: 'A few taps' },
    { id: 'done', label: 'Connected', description: 'Ready to print' },
  ];
  const noop = (): void => undefined;
</script>

{#snippet next()}
  <Button>
    Next
    <ArrowRightIcon aria-hidden="true" />
  </Button>
{/snippet}

<Story name="First Step" asChild>
  <StepWizard
    label="Steps to add a printer"
    {steps}
    current="file"
    title="Prepare the settings file"
    lead="The printer reads this file from a USB drive."
    actions={next}
  >
    <p class="text-sm">What the step asks for.</p>
  </StepWizard>
</Story>

<Story name="Middle Step" asChild>
  <StepWizard
    label="Steps to add a printer"
    {steps}
    current="printer"
    title="Set up the printer"
    onback={noop}
    actions={next}
  >
    <p class="text-sm">What the step asks for.</p>
  </StepWizard>
</Story>

<Story name="Finished" asChild>
  <StepWizard
    label="Steps to add a printer"
    {steps}
    current="done"
    finished
    title="The printer is connected"
  >
    <p class="text-sm">What comes next.</p>
  </StepWizard>
</Story>
