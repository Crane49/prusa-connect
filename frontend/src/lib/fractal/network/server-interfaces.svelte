<!--
  The Fractal interfaces of one server, read-only. The Diagnostics section
  mounts it when it opens, and that is when it reads
  (ADR-20261222-ayn rule 22).
-->
<script lang="ts">
  import {
    describeFault,
    formatDateTime,
    translateFor,
  } from '@prusa/connect-ui/i18n';
  import {
    Badge,
    Button,
    FaultAlert,
    ListingSkeleton,
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
  } from '@prusa/connect-ui/primitives';
  import { onMount } from 'svelte';
  import { SvelteSet } from 'svelte/reactivity';

  import { APP_NAMESPACE } from '../../i18n';
  import type {
    FractalInterface,
    FractalInterfaces,
  } from '../../stores/fractal-network.svelte';

  const {
    interfaces,
    place,
    name,
  }: {
    interfaces: FractalInterfaces;
    /** The node path of the server. */
    place: string;
    name: string;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.interfaces';

  onMount(() => {
    void interfaces.load(place);
  });

  const open = new SvelteSet<string>();
  const idOf = (item: FractalInterface): string =>
    `${item.interface}/${item.instance}`;
  const toggle = (id: string): void => {
    if (open.has(id)) open.delete(id);
    else open.add(id);
  };
</script>

<section class="flex flex-col gap-2" data-part="interfaces">
  <h3 class="text-sm font-medium">{t(KEY)}</h3>
  {#if interfaces.error !== undefined}
    <FaultAlert fault={describeFault(interfaces.error)} />
  {:else if interfaces.loading || interfaces.place !== place}
    <ListingSkeleton label={t(`${KEY}.loading`)} rows={2} />
  {:else if interfaces.items.length === 0}
    <p class="text-sm text-muted-foreground">{t(`${KEY}.empty`, { name })}</p>
  {:else}
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>{t(`${KEY}.interface`)}</TableHead>
          <TableHead>{t(`${KEY}.instance`)}</TableHead>
          <TableHead>{t(`${KEY}.data`)}</TableHead>
          <TableHead>{t(`${KEY}.updated`)}</TableHead>
          <TableHead>{t(`${KEY}.node`)}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {#each interfaces.items as item (idOf(item))}
          {@const id = idOf(item)}
          <TableRow>
            <TableCell>
              <Button
                variant="link"
                aria-expanded={open.has(id)}
                onclick={() => {
                  toggle(id);
                }}
              >
                {item.interface}
              </Button>
            </TableCell>
            <TableCell>{item.instance}</TableCell>
            <TableCell>
              <Badge variant={item.status === 'STALE' ? 'warning' : 'outline'}>
                {t(`${KEY}.${item.status}`)}
              </Badge>
            </TableCell>
            <TableCell>
              {#if item.updated_at > 0}
                {formatDateTime(new Date(item.updated_at))}
              {/if}
            </TableCell>
            <TableCell class="font-mono">{item.node}</TableCell>
          </TableRow>
          {#if open.has(id)}
            <TableRow data-part="props">
              <TableCell colspan={5}>
                {#if item.props_omitted}
                  {t(`${KEY}.omitted`)}
                {:else}
                  <pre
                    class="font-mono text-xs break-all whitespace-pre-wrap">{JSON.stringify(
                      item.props ?? {},
                      undefined,
                      2,
                    )}</pre>
                {/if}
              </TableCell>
            </TableRow>
          {/if}
        {/each}
      </TableBody>
    </Table>
  {/if}
</section>
