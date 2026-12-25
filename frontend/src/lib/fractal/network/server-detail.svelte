<!--
  The panel of the selected server (ADR-20261222-ayn rules 17 to 23). The page
  puts it beside the tree, over the end of the map or in a sheet. The caller
  keys it by the server, so what a person opened on one server is closed on the
  next.
-->
<script lang="ts">
  import XIcon from '@lucide/svelte/icons/x';
  import type { Link, LinkInstance } from '@prusa/connect-ui/data';
  import {
    formatDateTime,
    formatNumber,
    translateFor,
  } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Button,
    KeyValueList,
    type KeyValueRow,
  } from '@prusa/connect-ui/primitives';
  import { untrack } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import type { FractalInterfaces } from '../../stores/fractal-network.svelte';
  import { hostOf } from '../wizard/carried-out';
  import type { NetworkActions } from './actions';
  import ConnectionBadge from './connection-badge.svelte';
  import {
    aboveOf,
    type Network,
    type NetworkServer,
    SELF,
    unknownReasonOf,
  } from './network';
  import OwnConnections from './own-connections.svelte';
  import PrinterChips from './printer-chips.svelte';
  import { type PrintersByServer, printerSummaryOf } from './printers';
  import ServerActions from './server-actions.svelte';
  import ServerDiagnostics from './server-diagnostics.svelte';
  import { linkFaultOf, wantsOtherName } from './uplink-fault';
  import { nameOf, sinceText } from './words';

  let {
    network,
    server,
    link,
    reading,
    interfaces,
    printers,
    now,
    printersHref,
    documentation,
    actions,
    onclose,
    ondecided,
    heading = $bindable(),
  }: {
    network: Network;
    server: NetworkServer;
    link: Link;
    /** The link the network was built from. */
    reading: LinkInstance;
    interfaces: FractalInterfaces;
    /** Undefined until the printers are read. */
    printers: PrintersByServer | undefined;
    /** The time the last contact is counted from. */
    now: number;
    /** The printers page, for one server or for this one with all below it. */
    printersHref: (server?: string) => string;
    /** Where the documentation of this server is, with a slash at the end. */
    documentation?: string | undefined;
    actions?: NetworkActions | undefined;
    /** Closes the panel, where the page does not show it all the time. */
    onclose?: (() => void) | undefined;
    /** Called once this server took a decision about the server shown. */
    ondecided?: (() => void) | undefined;
    heading?: HTMLElement | undefined;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  const name = $derived(nameOf(server));
  const self = $derived(server.relation === 'self');
  // Nothing here counts what is under a server above, and a server that waits
  // or was removed passes nothing on.
  const counted = $derived(
    server.relation !== 'above' &&
      server.state !== 'waiting' &&
      server.state !== 'removed',
  );
  // What a person came to do stands over the technical part. The removal of a
  // server that works stands under it.
  const undecided = $derived(
    server.relation === 'deeper' ||
      (server.relation === 'direct' && server.state === 'waiting'),
  );
  const summary = $derived(printerSummaryOf(server, printers));

  // The link knows the connection to the server directly above alone, and both
  // ends of it say what is wrong.
  const fault = $derived(
    self || (server.relation === 'above' && server.state !== undefined)
      ? linkFaultOf(reading)
      : undefined,
  );

  // The states of a link that does not run are the last known ones, so nothing
  // here says that a server is lost now.
  const lost = $derived.by(() => {
    if (server.state !== 'lost' || server.relation === 'above')
      return undefined;
    if (!reading.running) return undefined;
    const direct = server.relation === 'direct';
    const above = aboveOf(network, server);
    const advice = t(`${KEY}.lostBelow.${direct ? 'direct' : 'further'}`, {
      name,
      above: above === undefined ? '' : nameOf(above),
    });

    return direct && link.access.operate
      ? `${advice} ${t(`${KEY}.lostBelow.remove`)}`
      : advice;
  });

  const PASSING = new Set(['joining', 'waiting', 'unavailable']);

  // The list of servers has no time. The interfaces of one server do, and
  // reading them takes a request, so only the panel says it.
  const stale = $derived(
    server.relation === 'deeper' &&
      server.state !== 'connected' &&
      server.reported &&
      link.access.operate,
  );
  const stalePlace = $derived(stale ? server.place : undefined);
  $effect(() => {
    if (stalePlace === undefined) return;
    // The read looks at the store it changes, and must not start itself again.
    untrack(() => void interfaces.load(stalePlace));
  });
  const lastData = $derived.by(() => {
    if (!stale || interfaces.place !== server.place) return undefined;
    const latest = Math.max(
      0,
      ...interfaces.items.map(({ updated_at }) => updated_at),
    );

    return latest === 0 ? undefined : new Date(latest).toISOString();
  });
  const since = $derived.by(() => {
    if (server.lastContact !== undefined) {
      return t(`${KEY}.lastContact`, {
        time: sinceText(server.lastContact, now),
      });
    }

    return lastData === undefined
      ? undefined
      : t(`${KEY}.lastData`, { time: sinceText(lastData, now) });
  });

  const times = $derived<[id: string, iso: string | undefined][]>([
    ['lastContact', server.lastContact],
    ['lastData', lastData],
    // The API gives no last contact with the server above, only this time.
    [
      'opened',
      server.relation === 'above' && server.state !== undefined
        ? reading.uplink?.connected_at
        : undefined,
    ],
  ]);
  const rows = $derived<KeyValueRow[]>([
    // The top server has its name as its place.
    ...(server.place === '' || server.place === server.name
      ? []
      : [{ id: 'place', label: t(`${KEY}.fact.place`), value: server.place }]),
    ...times.flatMap(([id, iso]) =>
      iso === undefined
        ? []
        : [
            {
              id,
              label: t(`${KEY}.fact.${id}`),
              value: formatDateTime(new Date(iso)),
            },
          ],
    ),
    ...(counted && server.reported
      ? [
          {
            id: 'servers',
            label: t(`${KEY}.fact.servers`),
            value: formatNumber(server.counts.servers),
          },
        ]
      : []),
    ...(counted && summary.total !== undefined
      ? [
          {
            id: 'printers',
            label: t(`${KEY}.fact.printers`),
            value: formatNumber(summary.total),
          },
        ]
      : []),
  ]);
</script>

{#snippet diagnostics()}
  <ServerDiagnostics
    {server}
    link={reading}
    {interfaces}
    {documentation}
    mayOperate={link.access.operate}
  />
{/snippet}

<section aria-label={t(`${KEY}.detail`, { name })} class="flex flex-col gap-4">
  <header class="flex items-start justify-between gap-2">
    <div class="flex min-w-0 flex-col gap-2">
      <h2
        bind:this={heading}
        tabindex="-1"
        class="text-base font-semibold wrap-anywhere outline-none"
      >
        {name}
      </h2>
      <div class="flex flex-wrap items-center gap-2 text-sm">
        <ConnectionBadge {server} full />
        {#if since !== undefined && lost === undefined}
          <span class="text-muted-foreground">{since}</span>
        {/if}
      </div>
    </div>
    {#if onclose}
      <Button
        variant="ghost"
        size="icon-sm"
        label={t(`${KEY}.detail.close`)}
        onclick={onclose}
      >
        <XIcon aria-hidden="true" />
      </Button>
    {/if}
  </header>

  {#if fault !== undefined}
    <Alert variant={PASSING.has(fault) ? 'warning' : 'destructive'}>
      <AlertDescription>
        {t(
          fault === 'waiting'
            ? `${KEY}.above.waiting`
            : `${KEY}.fault.${fault}`,
          { address: hostOf(reading.uplink?.address ?? '') },
        )}
      </AlertDescription>
      {#if wantsOtherName(fault) && actions?.onChangeName}
        <div>
          <Button variant="secondary" size="sm" onclick={actions.onChangeName}>
            {t(`${KEY}.changeName`)}
          </Button>
        </div>
      {/if}
    </Alert>
  {:else if lost !== undefined}
    <Alert variant="destructive">
      {#if since !== undefined}
        <AlertTitle>{since}</AlertTitle>
      {/if}
      <AlertDescription>{lost}</AlertDescription>
    </Alert>
  {/if}
  {#if server.state === undefined && server.relation === 'deeper'}
    <p class="text-sm text-muted-foreground">
      {t(`${KEY}.unknown.${unknownReasonOf(network, server)}`)}
    </p>
  {/if}

  <KeyValueList compact {rows} />
  {#if counted && summary.total !== 0}
    <div class="flex flex-col gap-2">
      <PrinterChips {summary} />
      {#if summary.total !== undefined}
        <div>
          <Button variant="secondary" size="sm">
            {#snippet child({ props }: { props: Record<string, unknown> })}
              <a
                {...props}
                href={printersHref(
                  server.key === SELF ? undefined : server.key,
                )}
              >
                {t(`${KEY}.printers.show`)}
              </a>
            {/snippet}
          </Button>
        </div>
      {/if}
    </div>
  {/if}

  {#if self}
    <OwnConnections {network} {reading} {actions}>
      {@render diagnostics()}
    </OwnConnections>
  {:else if undecided}
    <ServerActions {network} {server} {link} {ondecided} />
    {@render diagnostics()}
  {:else}
    {@render diagnostics()}
    {#if server.relation === 'direct'}
      <ServerActions {network} {server} {link} {ondecided} />
    {/if}
  {/if}
</section>
