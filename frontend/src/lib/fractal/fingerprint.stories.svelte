<!-- The two kinds of fingerprint, on a wide and on a narrow page. -->
<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import { ABOVE_FINGERPRINT, linkOf } from '../../test/fractal-samples';
  import Fingerprint from './fingerprint.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Fingerprint',
    component: Fingerprint,
  });

  const key = linkOf().public_key ?? '';
</script>

<Story
  name="Of A Server Above"
  args={{ server: 'hq.example.com', value: ABOVE_FINGERPRINT }}
/>

<Story name="Of A Key" args={{ server: 'brno', value: key }} />

<Story
  name="One Of Two"
  args={{
    server: 'brno',
    value: key,
    use: "Fingerprint of this server's key",
  }}
/>

<Story name="Narrow" asChild>
  <div class="w-72">
    <Fingerprint server="hq.example.com" value={ABOVE_FINGERPRINT} />
  </div>
</Story>
