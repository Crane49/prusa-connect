<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import PrinterChips from './printer-chips.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Printer Chips',
    component: PrinterChips,
  });

  const read = { printing: 73, ready: 147, notReporting: 0, read: 300 };
</script>

<Story name="Printing And Ready" asChild>
  <PrinterChips
    summary={{ total: 300, states: read, lost: false, unread: 0 }}
  />
</Story>

<Story name="Some Not Reporting" asChild>
  <PrinterChips
    summary={{
      total: 320,
      states: { ...read, ready: 0, notReporting: 14, read: 312 },
      lost: false,
      unread: 8,
    }}
  />
</Story>

<Story name="States Not Known" asChild>
  <PrinterChips
    summary={{ total: 12, states: undefined, lost: false, unread: 12 }}
  />
</Story>

<Story name="Nothing Reported Yet" asChild>
  <PrinterChips
    summary={{ total: undefined, states: undefined, lost: false, unread: 0 }}
  />
</Story>

<Story name="No Printers" asChild>
  <PrinterChips
    summary={{
      total: 0,
      states: { printing: 0, ready: 0, notReporting: 0, read: 0 },
      lost: false,
      unread: 0,
    }}
  />
</Story>

<Story name="Of A Lost Server" asChild>
  <PrinterChips
    summary={{
      total: 12,
      states: { printing: 0, ready: 0, notReporting: 12, read: 12 },
      lost: true,
      unread: 0,
    }}
  />
</Story>
