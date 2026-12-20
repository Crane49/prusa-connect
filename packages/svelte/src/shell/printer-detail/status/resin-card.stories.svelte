<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import type { Device } from '../../../domain';
  import { fakeDevice } from '../../../test/fakes';
  import ResinCard from './resin-card.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Screen components/Printer Detail/Resin',
    component: ResinCard,
  });

  /** A Form Studio 1 as the Formlabs driver writes it, with its state. */
  const formStudio = (state: Record<string, unknown>): Device => ({
    ...fakeDevice('form', 'Form Studio 1'),
    driver: 'formlabs',
    model: 'Form Studio 1',
    state: { '/formlabs/status': 'Printing', ...state },
  });

  /** Halfway through a print, with everything the Dashboard can give. */
  const printing = formStudio({
    '/state': 'PRINTING',
    '/formlabs/temperature': 31.3,
    '/formlabs/tank/material': 'FLGPGR05',
    '/formlabs/tank/name': 'Grey tank',
    '/formlabs/tank/layers_printed': 51234,
    '/formlabs/tank/print_time_s': 7201,
    '/formlabs/cartridges/c1/material': 'FLGPGR05',
    '/formlabs/cartridges/c1/name': 'Grey V5',
    '/formlabs/cartridges/c1/volume_ml': 1000,
    '/formlabs/cartridges/c1/remaining_ml': 500,
    '/formlabs/print/material_name': 'Grey V5',
    '/formlabs/print/layer': 300,
    '/formlabs/print/layer_count': 1200,
    '/formlabs/previous/name': 'bracket_v3',
    '/formlabs/previous/outcome': 'finished',
    '/formlabs/previous/finished_at': '2026-12-20T09:38:55-05:00',
    '/formlabs/events': [
      {
        at: '2026-12-20T09:38:55-05:00',
        label: 'Print finished',
        message: 'bracket_v3 finished on the platform.',
      },
      { at: '2026-12-20T08:22:49-05:00', label: 'Print started' },
    ],
  });

  /** What a Form Studio 1 on firmware 1.1.1 gives between prints. */
  const between = formStudio({
    '/state': 'READY',
    '/formlabs/status': 'Ready',
    '/formlabs/previous/name': 'Omegaone Mask',
    '/formlabs/previous/outcome': 'unknown',
    '/formlabs/previous/finished_at': '2026-12-18T14:38:48-05:00',
  });
</script>

<Story name="Printing, with the Dashboard" asChild>
  <ResinCard device={printing} />
</Story>

<Story name="Between prints, as a Form Studio 1 reports" asChild>
  <ResinCard device={between} />
</Story>

<Story name="At phone width" asChild>
  <div class="max-w-90">
    <ResinCard device={printing} />
  </div>
</Story>
