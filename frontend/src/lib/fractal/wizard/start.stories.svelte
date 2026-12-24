<!-- Where a person starts on a server that is in no network. -->
<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import Start from './start.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Start',
    component: Start,
  });

  const nothing = (): void => undefined;
</script>

<Story name="Both" args={{ onAccept: nothing, onJoin: nothing }} />
