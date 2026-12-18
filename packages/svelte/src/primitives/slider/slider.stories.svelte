<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import { NozzleIcon } from '../telemetry-icon';
  import Slider from './slider.svelte';

  const { Story } = defineMeta({
    title: 'Primitives/Slider',
    component: Slider,
    args: {
      type: 'single',
      value: 50,
      class: 'w-64',
      'aria-label': 'Volume',
    },
  });
</script>

{#snippet nozzleThumb()}
  <NozzleIcon aria-hidden="true" class="size-3" />
{/snippet}

<Story name="Default" />

<Story
  name="Two Thumb Range"
  args={{ type: 'multiple', value: [25, 75], 'aria-label': 'Price range' }}
/>

<Story name="Disabled" args={{ disabled: true }} />

<!-- `primary` is for a value that sets the machine, such as a print speed. -->
<Story name="Primary Tone" args={{ tone: 'primary', 'aria-label': 'Speed' }} />

<!-- A thumb can carry a picture of what it moves, as the Z slider of a printer does. -->
<Story
  name="Icon In The Thumb"
  args={{ tone: 'primary', thumb: nozzleThumb }}
/>

<Story
  name="Arrow Keys Move The Thumb And Aria Valuenow Follows"
  tags={['!dev', '!autodocs']}
/>

<Story name="Home And End Reach The Bounds" tags={['!dev', '!autodocs']} />
