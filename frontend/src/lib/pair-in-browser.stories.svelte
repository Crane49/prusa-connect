<!--
  What an app's embedded pairing page shows a person who is not signed in,
  drawn in the frame the app gives it.
-->
<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import EmbedFrame from './embed-frame.svelte';
  import PairInBrowser from './pair-in-browser.svelte';

  const { Story } = defineMeta({
    title: 'Parts/App/Pair in browser',
    component: PairInBrowser,
  });
</script>

<Story name="With a code" asChild>
  <EmbedFrame>
    <PairInBrowser code="ABCD-EFGH" origin="https://connect.example" />
  </EmbedFrame>
</Story>

<Story name="Without a code" asChild>
  <EmbedFrame
    ><PairInBrowser code="" origin="https://connect.example" /></EmbedFrame
  >
</Story>
