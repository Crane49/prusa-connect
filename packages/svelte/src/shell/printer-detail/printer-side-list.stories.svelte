<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import type { Device } from '../../domain';
  import { fakeDevice, fakeRemoteDevice } from '../../test/fakes';
  import PrinterSideList from './printer-side-list.svelte';

  const { Story } = defineMeta({
    title: 'Shell/Printer Side List',
    component: PrinterSideList,
  });

  const printer = (
    id: string,
    name: string,
    model: string,
    state: string,
  ): Device => ({
    ...fakeDevice(id, name),
    model,
    state: { '/state': state },
  });

  const fleet: Device[] = [
    printer('printer-1', 'CORE One, bench 1', 'COREONE', 'PRINTING'),
    printer('printer-2', 'MK4S, rack 3', 'MK4S', 'IDLE'),
    printer('printer-3', 'XL Multi-Tool, bay 2', 'XL', 'ATTENTION'),
    { ...printer('printer-4', 'MINI', 'MINI', 'IDLE'), connected: false },
  ];

  const hrefOf = (id: string): string => `#${id}`;
</script>

<Story name="Default" asChild>
  <div class="w-72">
    <PrinterSideList printers={fleet} chosenId="printer-2" {hrefOf} />
  </div>
</Story>

<!-- A name longer than the column is cut, and the whole of it is the title.
     A printer of a server below names that server. -->
<Story name="Long Names And A Server Below" asChild>
  <div class="w-72">
    <PrinterSideList
      printers={[
        printer(
          'printer-1',
          'MK4S, left-hand column, night shift, shelf B',
          'MK4S',
          'IDLE',
        ),
        {
          ...fakeRemoteDevice('printer-2', ['brno', 'zabovresky'], 'MK4'),
          model: 'MK4',
        },
        ...fleet.slice(1),
      ]}
      chosenId="printer-1"
      {hrefOf}
    />
  </div>
</Story>
