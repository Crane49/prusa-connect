<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import ProblemBadges from './problem-badges.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Problem Badges',
    component: ProblemBadges,
  });

  const counts = { servers: 12, printers: 40, lost: 3, waiting: 1, refused: 0 };
</script>

<Story name="Both" args={{ counts }} />

<Story
  name="Refused By The Server Above"
  args={{ counts: { ...counts, lost: 0, waiting: 0, refused: 1 } }}
/>

<Story name="Only Waiting" args={{ counts: { ...counts, lost: 0 } }} />
