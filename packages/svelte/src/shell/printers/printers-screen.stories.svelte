<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import type { Device } from '../../domain';
  import {
    fakeDevice,
    fakeListing,
    fakeListingStore,
    fakeRemoteDevice,
    searchFilter,
    sortOf,
    sourceFilter,
    stateFilter,
  } from '../../test/fakes';
  import LayersIcon from '@lucide/svelte/icons/layers';

  import { Button } from '../../primitives';
  import PrintersScreen from './printers-screen.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Screen components/Printers',
    component: PrintersScreen,
  });

  const MODELS = ['MK4S', 'CORE One', 'XL'];
  const STATES = ['PRINTING', 'IDLE', 'ATTENTION', 'ERROR', 'FINISHED'];

  const devicesOf = (count: number) =>
    Array.from({ length: count }, (_, index) => {
      const model = MODELS[index % MODELS.length] ?? 'MK4S';

      return {
        ...fakeDevice(`p${String(index)}`, `${model} #${String(1000 + index)}`),
        model,
        state: {
          '/state': STATES[index % STATES.length],
          // A CORE One reports its chamber, so its card shows the fourth box.
          ...(model === 'CORE One'
            ? {
                '/temperature/chamber': 38,
                '/temperature/chamber_target': 45,
              }
            : {}),
        },
        // An administrator, so each card offers Remove printer.
        actions: ['observe', 'operate', 'configure', 'administer'],
      };
    });

  /** What the server advertises for a fleet of these models and states. */
  const ADVERTISED = {
    filters: [
      searchFilter(),
      stateFilter(STATES),
      {
        param: 'model' as const,
        kind: 'multi' as const,
        values: MODELS.map((value) => ({ value, count: 4 })),
      },
    ],
    sorts: [
      sortOf('urgency'),
      sortOf('name'),
      sortOf('model'),
      sortOf('state'),
      sortOf('last_seen'),
      sortOf('id'),
    ],
  };

  const listingOf = (count: number, total = count) =>
    fakeListing({ ...ADVERTISED, items: devicesOf(count), total });

  const incomplete: readonly Device[] = [
    ...['PRINTING', 'PAUSED', 'ATTENTION', 'BUSY', 'IDLE', 'UNKNOWN'].map(
      (state) => ({
        ...fakeDevice(state, `${state} — no job details`),
        state: {
          '/state': state,
          '/tools/0/nozzle_temp': 180,
          '/temperature/bed': 60,
        },
      }),
    ),
    {
      ...fakeDevice('unnamed', 'PRINTING — unnamed active print'),
      state: { '/state': 'PRINTING' },
      job: {
        id: '',
        device_job_id: '7',
        display_name: '',
        path: '',
        progress: 0,
        running: true,
        state: 'PRINTING',
        time_remaining_ms: 0,
      },
    },
  ];

  // A resin printer beside a filament one: its card shows the resin, the
  // cartridge's resin left and the layer, where the other shows its heads.
  const resin: readonly Device[] = [
    {
      ...fakeDevice('form', 'FormStudio1-AquaUtopianPanther'),
      driver: 'formlabs',
      model: 'Form Studio 1',
      state: {
        '/state': 'PRINTING',
        '/formlabs/status': 'Printing',
        '/formlabs/tank/material': 'FLGPGR05',
        '/formlabs/print/material_name': 'Alpha Grey V1',
        '/formlabs/print/layer': 6,
        '/formlabs/print/layer_count': 577,
        '/formlabs/cartridges/c1/volume_ml': 1000,
        '/formlabs/cartridges/c1/remaining_ml': 620,
      },
      job: {
        id: 'run-now',
        device_job_id: 'run-now',
        display_name: 'RigMasterHands',
        path: 'dashboard/run-now',
        progress: 3,
        running: true,
        state: 'PRINTING',
        time_remaining_ms: 4_020_000,
      },
    },
    ...devicesOf(1),
  ];

  // Printers of the servers below sit among the printers of this one. One is
  // away from its server, so it reads as not reporting since its last word.
  const withServersBelow: readonly Device[] = [
    ...devicesOf(3),
    {
      ...fakeRemoteDevice('brno-1', ['brno'], 'Brno MK4S'),
      model: 'MK4S',
      state: {
        '/state': 'PRINTING',
        '/remote/connected': true,
        '/remote/control': true,
      },
    },
    {
      ...fakeRemoteDevice('zab-1', ['brno', 'zabovresky'], 'Žabovřesky XL'),
      model: 'XL',
      state: { '/state': 'IDLE', '/remote/connected': true },
    },
    {
      ...fakeRemoteDevice('zab-2', ['brno', 'zabovresky'], 'Žabovřesky CORE'),
      state: {
        '/state': 'PRINTING',
        '/remote/connected': false,
        '/remote/last_seen': Date.UTC(2026, 11, 19, 8, 30),
      },
    },
  ];

  const store = fakeListingStore();

  const onAdd = () => undefined;
</script>

<!--
  The React specification's own story titles, so the two sets line up: a fleet,
  a single printer, a pair, the empty instance and the load.
-->

<Story name="Fleet" asChild>
  <PrintersScreen listing={listingOf(12)} printerCount={12} {store} {onAdd} />
</Story>

<!-- What a module draws in the device-row slot (ADR-20261112-62y): one small
     control on every printer, in every view. -->
{#snippet rowEnd(deviceId: string)}
  <Button variant="ghost" size="icon-sm" label={`Set ${deviceId} as current`}>
    <LayersIcon aria-hidden="true" />
  </Button>
{/snippet}

<Story name="With A Module Control On Each Printer" asChild>
  <PrintersScreen
    listing={listingOf(6)}
    printerCount={6}
    {store}
    {onAdd}
    {rowEnd}
  />
</Story>

<Story name="With Printers Of The Servers Below" asChild>
  <PrintersScreen
    listing={fakeListing({
      ...ADVERTISED,
      filters: [
        ...ADVERTISED.filters,
        sourceFilter(['local', 'brno', 'brno/zabovresky']),
      ],
      sorts: [...ADVERTISED.sorts, sortOf('source')],
      items: withServersBelow,
      total: withServersBelow.length,
    })}
    printerCount={withServersBelow.length}
    {store}
    {onAdd}
  />
</Story>

<Story name="More Than One Page" asChild>
  <PrintersScreen
    listing={listingOf(50, 120)}
    printerCount={120}
    {store}
    {onAdd}
  />
</Story>

<Story name="Something Is Wrong" asChild>
  <PrintersScreen
    listing={fakeListing({
      ...ADVERTISED,
      items: devicesOf(12),
      issues: {
        affected: 5,
        counts: {},
        by_severity: { error: 2, warning: 3, info: 1 },
      },
    })}
    printerCount={12}
    {store}
    {onAdd}
  />
</Story>

<Story name="One Printer" asChild>
  <PrintersScreen listing={listingOf(1)} printerCount={1} {store} {onAdd} />
</Story>

<Story name="Nothing Registered Yet" asChild>
  <PrintersScreen listing={fakeListing()} printerCount={0} {store} {onAdd} />
</Story>

<Story name="Still Arriving" asChild>
  <PrintersScreen
    listing={fakeListing({ loading: true, loaded: false })}
    printerCount={0}
    {store}
    {onAdd}
  />
</Story>

<Story name="Incomplete Print Data" asChild>
  <PrintersScreen
    listing={fakeListing({
      ...ADVERTISED,
      items: incomplete,
      total: incomplete.length,
    })}
    printerCount={incomplete.length}
    {store}
    {onAdd}
  />
</Story>

<Story name="A Resin Printer Beside A Filament One" asChild>
  <PrintersScreen
    listing={fakeListing({ ...ADVERTISED, items: resin, total: resin.length })}
    printerCount={resin.length}
    {store}
    {onAdd}
  />
</Story>
