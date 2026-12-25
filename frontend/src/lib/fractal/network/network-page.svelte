<!--
  The body of the Fractal page (ADR-20261222-ayn): what waits for a decision,
  the counts of the whole network, the servers and the panel of the selected
  one.
-->
<script lang="ts">
  import ListTreeIcon from '@lucide/svelte/icons/list-tree';
  import NetworkIcon from '@lucide/svelte/icons/network';
  import type { Link } from '@prusa/connect-ui/data';
  import type { Device } from '@prusa/connect-ui/domain';
  import { describeFault, translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Button,
    Card,
    CardContent,
    EmptyState,
    FaultAlert,
    ListingSkeleton,
    PageHeader,
    Sheet,
    SheetContent,
    SheetTitle,
    Toggle,
    ViewModeToggle,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import type { FractalView } from '../../routes';
  import type {
    FractalInterfaces,
    FractalNetwork,
  } from '../../stores/fractal-network.svelte';
  import DeclaredInFile from '../declared-in-file.svelte';
  import { mainOf, restoreFocus } from '../focus';
  import { Start } from '../wizard';
  import type { NetworkActions } from './actions';
  import JoinRequests from './join-requests.svelte';
  import { isAlone, isTroubled, matchesOf, networkOf } from './network';
  import NetworkMap from './network-map.svelte';
  import NetworkTree from './network-tree.svelte';
  import type { NetworkView } from './network-view.svelte';
  import ProblemBadges from './problem-badges.svelte';
  import { printersByServerOf, printerSummaryOf } from './printers';
  import ServerDetail from './server-detail.svelte';
  import { nameOf, underText } from './words';

  let {
    link,
    nodes,
    interfaces,
    view,
    devices,
    printersHref,
    documentation,
    actions = {},
    shown = $bindable('tree'),
  }: {
    link: Link;
    nodes: FractalNetwork;
    interfaces: FractalInterfaces;
    view: NetworkView;
    /** The printers this person may see. Undefined until they are read. */
    devices: readonly Device[] | undefined;
    printersHref: (server?: string) => string;
    /** Where the documentation of this server is, with a slash at the end. */
    documentation?: string | undefined;
    actions?: NetworkActions;
    /** Which of the two shows the servers. */
    shown?: FractalView;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  const reading = $derived(link.current);
  // A person cannot start here on a server whose file declares the network, so
  // the page shows the server and says what to do in the file.
  const file = $derived(reading?.declared_in_file);
  const network = $derived(
    reading === undefined || (isAlone(reading) && file === undefined)
      ? undefined
      : networkOf(reading, nodes.nodes),
  );
  // The selected server may have left the network since.
  const selected = $derived(
    network?.servers.get(view.selected) ?? network?.self,
  );

  const printers = $derived(
    devices === undefined ? undefined : printersByServerOf(devices),
  );
  const requests = $derived(
    link.access.operate
      ? (network?.self.children ?? []).filter(
          ({ state }) => state === 'waiting',
        )
      : [],
  );
  const troubled = $derived(network !== undefined && isTroubled(network));

  // A sheet is another element than a panel in the page, so CSS cannot turn
  // one into the other. Below this width there is no room for a panel.
  const PANEL_WIDTH = 768;
  let width = $state(0);
  const narrow = $derived(width > 0 && width < PANEL_WIDTH);
  const detailShown = $derived(view.detail || (shown === 'tree' && !narrow));

  // Counted from a clock that moves, so "5 minutes ago" does not stand still.
  const CLOCK_MS = 30_000;
  let now = $state(Date.now());
  $effect(() => {
    const timer = setInterval(() => {
      now = Date.now();
    }, CLOCK_MS);

    return () => {
      clearInterval(timer);
    };
  });

  // The server a person decided about leaves the list and may leave the panel.
  let requestsHeading = $state<HTMLElement>();
  let detailHeading = $state<HTMLElement>();
  const focusRequests = (): void => {
    void restoreFocus(() => requestsHeading ?? mainOf());
  };
  const focusDetail = (): void => {
    void restoreFocus(() => detailHeading ?? mainOf());
  };

  const mayStart = $derived(
    link.access.connect && (actions.onJoin ?? actions.onAccept) !== undefined,
  );
</script>

{#snippet detail(onclose?: () => void)}
  {#if network && selected && reading}
    {#key selected.key}
      <ServerDetail
        {network}
        server={selected}
        {link}
        {reading}
        {interfaces}
        {printers}
        {now}
        {printersHref}
        {documentation}
        {actions}
        {onclose}
        ondecided={focusDetail}
        bind:heading={detailHeading}
      />
    {/key}
  {/if}
{/snippet}

{#snippet views()}
  <ViewModeToggle
    label={t(`${KEY}.view`)}
    value={shown}
    onValueChange={(next: string) => {
      shown = next === 'map' ? 'map' : 'tree';
    }}
    options={[
      { value: 'tree', label: t(`${KEY}.view.tree`), icon: ListTreeIcon },
      { value: 'map', label: t(`${KEY}.view.map`), icon: NetworkIcon },
    ]}
  />
{/snippet}

{#snippet retry()}
  <Button variant="secondary" size="sm" onclick={() => void link.load()}>
    {t(`${KEY}.retry`)}
  </Button>
{/snippet}

<div class="@container/network flex flex-col gap-4" bind:clientWidth={width}>
  <PageHeader
    title={t(`${KEY}.title`)}
    {...network === undefined ? {} : { actions: views }}
  />

  {#if link.error?.status === 403 || (link.loaded && !link.declared && link.accessRead && !link.access.configure)}
    <Card>
      <CardContent>
        <EmptyState
          icon={NetworkIcon}
          headingLevel="h2"
          heading={t(`${KEY}.refused.heading`)}
          description={t(`${KEY}.refused.note`)}
        />
      </CardContent>
    </Card>
  {:else if !link.loaded && link.error !== undefined}
    <FaultAlert fault={describeFault(link.error)} actions={retry} />
  {:else if !link.loaded || (!link.declared && !link.accessRead)}
    <ListingSkeleton label={t(`${KEY}.loading`)} rows={6} />
  {:else if network === undefined || selected === undefined || reading === undefined}
    {#if mayStart}
      <Start {...actions} />
    {:else}
      <Card>
        <CardContent>
          <EmptyState
            icon={NetworkIcon}
            headingLevel="h2"
            heading={t(`${KEY}.empty.heading`)}
            description={t(`${KEY}.empty.note`)}
          />
        </CardContent>
      </Card>
    {/if}
  {:else}
    {#if link.error !== undefined}
      <Alert variant="warning">
        <AlertDescription>{t(`${KEY}.stale.failed`)}</AlertDescription>
      </Alert>
    {/if}
    {#if file !== undefined}
      <DeclaredInFile {file} enabled={link.enabled} />
    {/if}
    {#if !link.enabled && file === undefined}
      <Alert>
        <AlertTitle>{t(`${KEY}.off.title`)}</AlertTitle>
        <AlertDescription>{t(`${KEY}.off.note`)}</AlertDescription>
      </Alert>
    {:else if link.enabled && !link.running}
      <Alert variant="warning">
        <AlertTitle>{t(`${KEY}.stopped.title`)}</AlertTitle>
        <AlertDescription>{t(`${KEY}.stopped.note`)}</AlertDescription>
      </Alert>
    {:else if link.enabled && nodes.error !== undefined}
      <Alert variant="warning">
        <AlertDescription>
          {t(
            nodes.nodes === undefined
              ? `${KEY}.deeper.failed`
              : `${KEY}.stale.failed`,
          )}
        </AlertDescription>
      </Alert>
    {/if}

    {#if requests.length > 0}
      <JoinRequests
        servers={requests}
        {link}
        shownElsewhere={detailShown ? selected.key : undefined}
        ondecided={focusRequests}
        bind:heading={requestsHeading}
      />
    {/if}

    <div class="flex flex-wrap items-center gap-2 text-sm" data-part="counts">
      <span class="text-muted-foreground">
        {t(`${KEY}.below`, { count: network.counts.servers })} · {underText(
          0,
          printerSummaryOf(network.self, printers).total,
        )}
      </span>
      <ProblemBadges counts={network.counts} />
      {#if troubled || view.filter.problems}
        <Toggle
          class="ms-auto"
          variant="outline"
          size="sm"
          pressed={view.filter.problems}
          onPressedChange={(problems: boolean) => {
            view.narrow({ problems });
            const first = matchesOf(network, { search: '', problems })[0];
            if (problems && first !== undefined) view.point(first.server.key);
          }}
        >
          {t(`${KEY}.problems`)}
        </Toggle>
      {/if}
    </div>

    {#if shown === 'map'}
      <Card>
        <CardContent>
          <NetworkMap
            {network}
            {view}
            {printers}
            {now}
            complete={nodes.nodes !== undefined}
            onOpenGroup={(above: string) => {
              view.openBranch(above);
              shown = 'tree';
            }}
            drawer={view.detail && !narrow ? detail : undefined}
          />
        </CardContent>
      </Card>
    {:else}
      <div class="network-panes grid grid-cols-1 items-start gap-4">
        <Card>
          <CardContent>
            <NetworkTree {network} {view} {printers} {now} />
          </CardContent>
        </Card>
        {#if !narrow}
          <Card>
            <CardContent>{@render detail()}</CardContent>
          </Card>
        {/if}
      </div>
    {/if}

    <Sheet
      open={narrow && view.detail}
      onOpenChange={(open: boolean) => {
        if (!open) view.closeDetail();
      }}
    >
      <SheetContent side="bottom">
        <SheetTitle class="sr-only">
          {t(`${KEY}.detail`, { name: nameOf(selected) })}
        </SheetTitle>
        <div class="network-sheet overflow-y-auto p-4">{@render detail()}</div>
      </SheetContent>
    </Sheet>
  {/if}
</div>

<style>
  /* Leaves a part of the page in sight, so the way back is plain. */
  .network-sheet {
    max-block-size: calc(85svh - var(--app-phone-bar-height, 0px));
    /* The bar of the phone lies over the end of the sheet. */
    margin-block-end: var(--app-phone-bar-height, 0px);
  }

  @container network (min-inline-size: 48rem) {
    .network-panes {
      grid-template-columns: minmax(0, 1fr) minmax(20rem, 26rem);
    }
  }
</style>
