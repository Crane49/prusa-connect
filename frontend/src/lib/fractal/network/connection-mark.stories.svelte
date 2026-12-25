<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import ConnectionMark from './connection-mark.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Connection Mark',
    component: ConnectionMark,
  });
</script>

<Story name="Every State" asChild>
  <div class="flex gap-4">
    <ConnectionMark state="connected" />
    <ConnectionMark state="lost" />
    <ConnectionMark state="waiting" />
    <ConnectionMark state="unknown" />
    <ConnectionMark state="removed" />
  </div>
</Story>
