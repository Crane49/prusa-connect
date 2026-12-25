<!--
  The servers that wait for a decision of this one (ADR-20261222-ayn rule 19),
  at the top of the page, so a person who comes from a notice does not have to
  look for them in the tree.
-->
<script lang="ts">
  import type { Link } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Button,
    Card,
    CardContent,
    CardDescription,
    CardHeader,
    CardTitle,
    FaultAlert,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import Fingerprint from '../fingerprint.svelte';
  import { requestExpiryText } from '../request-expiry';
  import { setupFaultTextOf } from '../wizard/setup-fault';
  import ConnectionMark from './connection-mark.svelte';
  import JoinDecision from './join-decision.svelte';
  import type { NetworkServer } from './network';
  import { nameOf } from './words';

  let {
    servers,
    link,
    shownElsewhere,
    ondecided,
    heading = $bindable(),
  }: {
    /** The servers directly below that wait. */
    servers: readonly NetworkServer[];
    link: Link;
    /** The key of the server whose panel says a refusal already. */
    shownElsewhere: string | undefined;
    /** Called once this server took a decision about one of them. */
    ondecided?: (() => void) | undefined;
    heading?: HTMLElement | undefined;
  } = $props();

  const uid = $props.id();
  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  // A server can keep hundreds of requests, and the network is under them.
  const FIRST = 3;
  let all = $state(false);
  const shown = $derived(all ? servers : servers.slice(0, FIRST));

  // This server keeps every request for the same time.
  const expiry = $derived(
    servers[0]?.node && requestExpiryText(servers[0].node),
  );

  const refusalOf = (server: NetworkServer) => {
    const refused = link.refusalOf(server.name);

    return refused === undefined || server.key === shownElsewhere
      ? undefined
      : setupFaultTextOf(refused);
  };
</script>

<section aria-labelledby="{uid}-heading">
  <Card>
    <CardHeader>
      <CardTitle>
        <h2
          bind:this={heading}
          id="{uid}-heading"
          tabindex="-1"
          class="outline-none"
        >
          {t(`${KEY}.requests.heading`, { count: servers.length })}
        </h2>
      </CardTitle>
      <CardDescription>
        {t(`${KEY}.requests.note`)}
        {expiry}
      </CardDescription>
    </CardHeader>
    <CardContent class="flex flex-col gap-3">
      <ul class="flex flex-col">
        {#each shown as server (server.key)}
          <li
            class="flex flex-col gap-2 border-t border-border py-3 first:border-t-0 first:pt-0"
          >
            <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
              <ConnectionMark state="waiting" />
              <div class="flex min-w-0 flex-1 basis-60 flex-col gap-0.5">
                <span class="text-sm font-medium wrap-anywhere">
                  {nameOf(server)}
                </span>
                {#if server.node?.address !== undefined}
                  <span class="text-xs wrap-anywhere text-muted-foreground">
                    {server.node.address}
                  </span>
                {/if}
              </div>
              <JoinDecision {server} {link} {ondecided} />
            </div>
            {#if server.node?.public_key === undefined}
              <p class="text-sm text-muted-foreground">
                {t(`${KEY}.approve.noKey`)}
              </p>
            {:else}
              <Fingerprint
                server={nameOf(server)}
                value={server.node.public_key}
              />
            {/if}
            <FaultAlert fault={refusalOf(server)} />
          </li>
        {/each}
      </ul>
      {#if shown.length < servers.length}
        <div>
          <Button
            variant="ghost"
            size="sm"
            onclick={() => {
              all = true;
            }}
          >
            {t(`${KEY}.requests.all`, { count: servers.length })}
          </Button>
        </div>
      {/if}
    </CardContent>
  </Card>
</section>
