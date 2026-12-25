<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import NumberedStep from './numbered-step.svelte';

  const { Story } = defineMeta({
    title: 'Primitives/Numbered Step',
    component: NumberedStep,
  });
</script>

<Story name="In A List" asChild>
  <ol class="flex flex-col gap-4">
    <NumberedStep number={1}>Open the settings of the printer.</NumberedStep>
    <NumberedStep number={2}>
      <span>Choose Network, then Prusa Connect.</span>
      <span class="text-muted-foreground">
        A longer action keeps its number at the first line.
      </span>
    </NumberedStep>
  </ol>
</Story>
