<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import SourcePath from './source-path.svelte';

  const { Story } = defineMeta({
    title: 'Primitives/SourcePath',
    component: SourcePath,
  });
</script>

<!-- Omitted Local: a printer of this server draws nothing, so there is nothing to look at. -->

<Story name="One Server Below" args={{ path: ['brno'] }} />

<Story name="Two Levels Below" args={{ path: ['brno', 'zabovresky'] }} />

<Story name="Cut Short" asChild>
  <div class="flex w-40 border border-border p-2">
    <SourcePath path={['headquarters', 'brno-workshop', 'zabovresky-lab']} />
  </div>
</Story>
