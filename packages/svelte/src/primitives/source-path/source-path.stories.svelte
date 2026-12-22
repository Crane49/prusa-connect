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

<!-- Beside a model, as a printer card draws it: the path takes what is left
     and gives way first, and both sit on one baseline. -->
<Story name="Beside A Model In A Narrow Row" asChild>
  <div class="w-48 border border-border p-2">
    <p class="flex min-w-0 items-baseline gap-2 text-xs text-muted-foreground">
      <span class="min-w-0 truncate">CORE One</span>
      <SourcePath
        path={['headquarters', 'brno-workshop', 'zabovresky-lab']}
        class="flex-1"
      />
    </p>
  </div>
</Story>
